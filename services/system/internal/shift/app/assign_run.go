package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 自動割り当ての実行（旧 Hono の assign/runner.ts の写し）。要求とは別の goroutine で動かし、要求の ctx が切れても続ける。
// 同時に走らせるのは 1 つだけ（この process の中の判定と、DB の running の判定の両方）。
// 進行（phase）と結果は assignment_runs に保存し、画面はそれをポーリングする。結果は案として残すだけで、割り当ては変えない。

// runJobs は実行の goroutine の管理（server.go の cleanup・drain・WaitGroup と同じ書き方）。
type runJobs struct {
	mu   sync.Mutex
	busy bool
	// stopped はサーバーを止め始めたか。止めたあとは新しい実行を始めない
	stopped bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// Start は実行を始める（旧 runner.start）。実行中なら ErrRunAlreadyActive。作った実行を返す。
// 実行は要求の ctx とは別に動く（要求が切れても続ける）。止まるのは Serve の ctx が終わったとき。
func (s *AssignService) Start(ctx context.Context, actor Actor, o domain.RunOptions) (domain.Run, error) {
	j := &s.jobs
	j.mu.Lock()
	if j.busy || j.stopped {
		j.mu.Unlock()
		return domain.Run{}, ErrRunAlreadyActive
	}
	j.busy = true
	// 計算の ctx は、止める側（Serve）が作成の途中でも取り消せるように、先に用意する
	jctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j.cancel = cancel
	j.wg.Add(1)
	j.mu.Unlock()

	var run domain.Run
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, lockRun); err != nil {
			return err
		}
		if err := s.Store.FailStaleRuns(ctx, s.now().Add(-domain.StaleRunAge)); err != nil {
			return err
		}
		running, err := s.Store.HasRunningRun(ctx)
		if err != nil {
			return err
		}
		if running {
			return ErrRunAlreadyActive
		}
		run, err = s.Store.InsertRun(ctx, actor.LegacyID, o)
		return err
	})
	finish := func() {
		cancel()
		j.mu.Lock()
		j.busy, j.cancel = false, nil
		j.mu.Unlock()
		j.wg.Done()
	}
	if err != nil {
		finish()
		return domain.Run{}, err
	}
	go func() {
		defer finish()
		s.execute(jctx, run, o)
	}()
	return run, nil
}

// Serve は実行の見張り（サーバーの workers に載せる）。起動のときと1分ごとに、取り残された running を failed にする。
// 動いている実行は、制限時間の最大（300 秒）より前に始まったものだけを対象にする（切り替えの間、旧 Hono の実行を巻き込まない）。
// ctx が終わったら、動いている実行を止めて（failed になる）、終わるまで待つ。
func (s *AssignService) Serve(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for ctx.Err() == nil {
		if err := s.Runner.Run(ctx, func(ctx context.Context) error {
			return s.Store.FailStaleRuns(ctx, s.now().Add(-domain.StaleRunAge))
		}); err != nil && ctx.Err() == nil {
			s.logger().WarnContext(ctx, "assign: 取り残された実行の掃除", "err", err)
		}
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
	j := &s.jobs
	j.mu.Lock()
	j.stopped = true
	if j.cancel != nil {
		j.cancel()
	}
	j.mu.Unlock()
	j.wg.Wait()
}

// execute は実行を1回行う。失敗（panic を含む）は failed として残し、プロセスを落とさない。
func (s *AssignService) execute(ctx context.Context, run domain.Run, o domain.RunOptions) {
	defer func() {
		if p := recover(); p != nil {
			s.logger().ErrorContext(ctx, "assign: 実行が panic しました", "run", run.ID, "panic", fmt.Sprint(p))
			s.failRun(ctx, run.ID, fmt.Sprint(p))
		}
	}()
	if err := s.compute(ctx, run.ID, o); err != nil {
		s.failRun(ctx, run.ID, err.Error())
	}
}

// failRun は実行を failed にする。止められた後でも書けるように、ctx の取消しは外す。
func (s *AssignService) failRun(ctx context.Context, id int, msg string) {
	ctx = context.WithoutCancel(ctx)
	failed := "failed"
	if err := s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.Store.UpdateRun(ctx, id, RunPatch{Status: &failed, Phase: &failed, Error: &msg})
	}); err != nil {
		s.logger().ErrorContext(ctx, "assign: 実行の失敗を書けませんでした", "run", id, "err", err)
	}
}

// compute は割り当てを計算して案にする（旧 runner.execute）。
func (s *AssignService) compute(ctx context.Context, id int, o domain.RunOptions) error {
	if err := s.setPhase(ctx, id, "loading"); err != nil {
		return err
	}
	sn, err := s.snapshot(ctx)
	if err != nil {
		return err
	}
	dept := o.DepartmentID
	version := sn.version(dept)
	// その部門の枠だけを割り当てる（他の枠の割り当ては固定として扱う）
	scoped := domain.ScopeToDepartment(sn.in, pairsOf(sn.assignments), dept)
	ids := map[int]bool{}
	for _, sl := range scoped.Slots {
		ids[sl.ID] = true
	}
	mine := []domain.Assignment{}
	for _, a := range sn.assignments {
		if ids[a.SlotID] {
			mine = append(mine, a)
		}
	}
	fixed := []domain.Pair{}
	for _, a := range mine {
		if o.Mode == domain.RunModeFill || a.Locked || a.Status == "confirmed" {
			fixed = append(fixed, a.Pair())
		}
	}
	input := scoped
	input.Locked = []domain.Pair{}
	for _, l := range scoped.Locked {
		if !ids[l.SlotID] {
			input.Locked = append(input.Locked, l)
		}
	}
	input.Locked = append(input.Locked, fixed...)

	if err := s.setPhase(ctx, id, "solving"); err != nil {
		return err
	}
	result, err := s.Solver.Solve(ctx, input, domain.SolveOptions{TimeLimitSeconds: o.TimeLimitSeconds, BalanceHours: o.BalanceHours})
	if err != nil {
		return err
	}
	if err := s.setPhase(ctx, id, "saving"); err != nil {
		return err
	}

	before := map[domain.Pair]bool{}
	for _, a := range mine {
		before[a.Pair()] = true
	}
	after := map[domain.Pair]bool{}
	for _, p := range fixed {
		after[p] = true
	}
	for _, p := range result.Assignments {
		after[p] = true
	}
	add := []domain.Pair{}
	for _, p := range result.Assignments {
		if !before[p] {
			add = append(add, p)
		}
	}
	remove := []domain.Pair{}
	for _, a := range mine {
		if !after[a.Pair()] {
			remove = append(remove, a.Pair())
		}
	}
	held := append(append([]domain.Pair{}, input.Locked...), result.Assignments...)
	shortages := domain.FindShortages(input.Slots, held)
	people := 0
	for _, sh := range shortages {
		people += sh.Missing
	}
	summary := domain.RunSummary{
		DepartmentID: dept, Assigned: len(add), Removed: len(remove),
		ShortageSlots: len(shortages), ShortagePeople: people,
		SolverStatus: result.Status, BalanceHours: o.BalanceHours, Mode: o.Mode,
	}
	done := "done"
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.Store.UpdateRun(ctx, id, RunPatch{
			Status: &done, Phase: &done, Result: &summary,
			Proposal: &domain.Proposal{Version: version, Add: add, Remove: remove},
		})
	})
}

// setPhase は進行の段階を書く。
func (s *AssignService) setPhase(ctx context.Context, id int, phase string) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.Store.UpdateRun(ctx, id, RunPatch{Phase: &phase})
	})
}

func (s *AssignService) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}
