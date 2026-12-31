package pg_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	shiftpg "github.com/fumikun/hr/services/system/internal/shift/adapter/out/pg"
	shiftapp "github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 旧 Hono の assign/store.pg.test.ts・routes の割り当てのケースの写し（並行・適用の二重送信・公開と再公開・版・制約）。
// ソルバーは偽物。実際の HiGHS は要らない。

type fakeAudit struct {
	mu     sync.Mutex
	events []auditport.Event
}

func (f *fakeAudit) Record(_ context.Context, e auditport.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return nil
}

// fakeSolver は pick の組を返す。gate があれば、閉じられるまで待つ（同時の実行を試すため）。
type fakeSolver struct {
	pick func(in domain.SolveInput) []domain.Pair
	gate chan struct{}
}

func (f *fakeSolver) Solve(ctx context.Context, in domain.SolveInput, _ domain.SolveOptions) (domain.SolveResult, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return domain.SolveResult{}, ctx.Err()
		}
	}
	var out []domain.Pair
	if f.pick != nil {
		out = f.pick(in)
	}
	return domain.SolveResult{Assignments: out, Status: "Optimal"}, nil
}

type fixture struct {
	pool  *pgxpool.Pool
	r     *tx.PgxRunner
	audit *fakeAudit
	clk   clock.Clock
	dept  int
	slots [2]int
	users [2]int
}

func newService(f fixture, sv shiftapp.Solver) *shiftapp.AssignService {
	return &shiftapp.AssignService{
		Store:  shiftpg.NewStore(f.r),
		Runner: f.r,
		Audit:  f.audit,
		Clock:  f.clk,
		Outbox: outbox.NewStore(idgen.V7{}, f.clk),
		Solver: sv,
	}
}

// setup は部門 1・持ち場 1・枠 2・人 2 を作る（人はどちらも初回確認済み）。
func setup(t *testing.T) fixture {
	t.Helper()
	pool := testdb.New(t, true)
	f := fixture{pool: pool, r: tx.NewRunner(pool), audit: &fakeAudit{}, clk: clock.NewFake(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))}
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(ctx, `INSERT INTO departments (name) VALUES ('本部') RETURNING id`).Scan(&f.dept); err != nil {
		t.Fatal(err)
	}
	var post int
	if err := pool.QueryRow(ctx, `INSERT INTO posts (department_id, name, restricted) VALUES ($1, '受付', false) RETURNING id`, f.dept).Scan(&post); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC) // JST 9:00
	for i := range f.slots {
		start := base.Add(time.Duration(i) * time.Hour)
		if err := pool.QueryRow(ctx, `INSERT INTO shift_slots (department_id, post_id, starts_at, ends_at, min_people, max_people)
VALUES ($1, $2, $3, $4, 1, 2) RETURNING id`, f.dept, post, start, start.Add(time.Hour)).Scan(&f.slots[i]); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, email, name, is_admin, first_login_confirmed_at) VALUES (9001, 'admin@example.test', '管理者', true, now())`)
	for i := range f.users {
		id := 9100 + i
		f.users[i] = id
		exec(`INSERT INTO users (id, email, name, first_login_confirmed_at) VALUES ($1, $2, $3, now())`,
			id, "u"+string(rune('a'+i))+"@example.test", "人"+string(rune('a'+i)))
		exec(`INSERT INTO user_roles (user_id, department_id) VALUES ($1, $2)`, id, f.dept)
	}
	return f
}

var adminActor = shiftapp.Actor{LegacyID: 9001}

func TestOnlyOneRunAtATime(t *testing.T) {
	f := setup(t)
	gate := make(chan struct{})
	svc := newService(f, &fakeSolver{gate: gate})
	opts := domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: domain.RunModeFill}

	first, err := svc.Start(context.Background(), adminActor, opts)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	// 同じ process の二つ目（まだ動いている）
	if _, err := svc.Start(context.Background(), adminActor, opts); !errors.Is(err, shiftapp.ErrRunAlreadyActive) {
		t.Errorf("second start in process = %v, want ErrRunAlreadyActive", err)
	}
	// 別の process（DB の running で止まる）
	other := newService(f, &fakeSolver{gate: gate})
	if _, err := other.Start(context.Background(), adminActor, opts); !errors.Is(err, shiftapp.ErrRunAlreadyActive) {
		t.Errorf("second start across processes = %v, want ErrRunAlreadyActive", err)
	}
	close(gate)
	waitRun(t, f, first.ID)
}

// waitRun は実行が終わるまで待つ（done か failed）。
func waitRun(t *testing.T, f fixture, id int) domain.Run {
	t.Helper()
	svc := newService(f, nil)
	for i := 0; i < 500; i++ {
		r, err := svc.Store.GetRun(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if r.Status != "running" {
			return *r
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return domain.Run{}
}

func TestRunFailsWhenSolverMissing(t *testing.T) {
	f := setup(t)
	// 未設定のソルバーの応答は failed として残る（プロセスは落ちない）
	svc := newService(f, unconfigured{})
	run, err := svc.Start(context.Background(), adminActor, domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: "fill"})
	if err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, f, run.ID)
	if r.Status != "failed" || r.Error == nil || *r.Error != "solver is not configured" {
		t.Errorf("run = %+v, want failed with solver message", r)
	}
}

type unconfigured struct{}

func (unconfigured) Solve(context.Context, domain.SolveInput, domain.SolveOptions) (domain.SolveResult, error) {
	return domain.SolveResult{}, errors.New("solver is not configured")
}

func TestApplyOnlyOnceAndDiscardedAfter(t *testing.T) {
	f := setup(t)
	pick := func(domain.SolveInput) []domain.Pair {
		return []domain.Pair{{UserID: f.users[0], SlotID: f.slots[0]}, {UserID: f.users[1], SlotID: f.slots[1]}}
	}
	svc := newService(f, &fakeSolver{pick: pick})
	run, err := svc.Start(context.Background(), adminActor, domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: domain.RunModeFill})
	if err != nil {
		t.Fatal(err)
	}
	done := waitRun(t, f, run.ID)
	if done.Proposal == nil || len(done.Proposal.Add) != 2 {
		t.Fatalf("proposal = %+v", done.Proposal)
	}
	// 二重の送信: 同時に二つ適用して、片方だけ通る
	var mu sync.Mutex
	outcomes := []shiftapp.ApplyOutcome{}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := svc.Apply(context.Background(), adminActor, run.ID)
			if err != nil {
				t.Errorf("apply: %v", err)
				return
			}
			mu.Lock()
			outcomes = append(outcomes, o)
			mu.Unlock()
		}()
	}
	wg.Wait()
	ok := 0
	for _, o := range outcomes {
		if o == shiftapp.ApplyOK {
			ok++
		}
	}
	if ok != 1 {
		t.Errorf("apply outcomes = %v, want exactly one ApplyOK", outcomes)
	}
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM assignments WHERE source = 'auto'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("auto assignments = %d, want 2", n)
	}
	// 適用のあとの案は閉じている（破棄もできない）
	if ok, _ := svc.Discard(context.Background(), run.ID); ok {
		t.Errorf("discard after apply = true, want false")
	}
}

func TestApplyStaleWhenAssignmentsChanged(t *testing.T) {
	f := setup(t)
	svc := newService(f, &fakeSolver{pick: func(domain.SolveInput) []domain.Pair {
		return []domain.Pair{{UserID: f.users[0], SlotID: f.slots[0]}}
	}})
	run, _ := svc.Start(context.Background(), adminActor, domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: "fill"})
	waitRun(t, f, run.ID)
	// 案を作ったあとに、手で入れる（部門の版が変わる）
	if _, err := svc.Add(context.Background(), adminActor, domain.Pair{UserID: f.users[1], SlotID: f.slots[1]}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if o, err := svc.Apply(context.Background(), adminActor, run.ID); err != nil || o != shiftapp.ApplyStale {
		t.Errorf("apply = %v, %v; want ApplyStale", o, err)
	}
	// 捨てられているので、二度目は not_found 相当
	if o, _ := svc.Apply(context.Background(), adminActor, run.ID); o != shiftapp.ApplyNotFound {
		t.Errorf("second apply = %v, want ApplyNotFound", o)
	}
}

func TestPublishThenChangeThenRepublish(t *testing.T) {
	f := setup(t)
	svc := newService(f, &fakeSolver{})
	ctx := context.Background()
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[0], SlotID: f.slots[0]}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// 初めての公開: 初回なので変更の記録は残らず、イベントは initial=true
	n, err := svc.Confirm(ctx, adminActor, f.dept, nil)
	if err != nil || n != 1 {
		t.Fatalf("first confirm = %d, %v", n, err)
	}
	var topic string
	var payload []byte
	if err := f.pool.QueryRow(ctx, `SELECT topic, payload FROM outbox_events ORDER BY created_at DESC LIMIT 1`).Scan(&topic, &payload); err != nil {
		t.Fatal(err)
	}
	if topic != domain.TopicShiftPublished || string(payload) == "" {
		t.Errorf("outbox topic = %s", topic)
	}
	// 変更して再公開: 追加された人の変更が、本人の未確認の変更に残る
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[1], SlotID: f.slots[1]}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.Confirm(ctx, adminActor, f.dept, nil); err != nil || n != 1 {
		t.Fatalf("second confirm = %d, %v", n, err)
	}
	var changes int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM shift_changes WHERE user_id = $1 AND acknowledged_at IS NULL`, f.users[1]).Scan(&changes); err != nil {
		t.Fatal(err)
	}
	if changes != 1 {
		t.Errorf("open changes for added user = %d, want 1", changes)
	}
	// 公開を解除: 見えなくなった人数
	if n, err := svc.Unconfirm(ctx, adminActor, f.dept); err != nil || n != 2 {
		t.Errorf("unconfirm = %d, %v; want 2", n, err)
	}
}

func TestConfirmRejectsStaleVersion(t *testing.T) {
	f := setup(t)
	svc := newService(f, &fakeSolver{})
	ctx := context.Background()
	stale := "999-0000000000000000"
	if _, err := svc.Confirm(ctx, adminActor, f.dept, &stale); !errors.Is(err, shiftapp.ErrAssignStale) {
		t.Errorf("confirm with bad version = %v, want ErrAssignStale", err)
	}
	if _, err := svc.Confirm(ctx, adminActor, 9999, nil); !errors.Is(err, domain.ErrUnknownDepartment) {
		t.Errorf("confirm unknown department = %v", err)
	}
}

func TestAddChecksDoubleBookingAndUnknowns(t *testing.T) {
	f := setup(t)
	svc := newService(f, &fakeSolver{})
	ctx := context.Background()
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[0], SlotID: f.slots[0]}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// 同じ人を、時間の重なる枠（ここでは同じ時間帯の別の枠はないので、同じ枠の二重）
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[0], SlotID: f.slots[0]}, nil, nil); !errors.Is(err, shiftapp.ErrAssignExists) {
		t.Errorf("duplicate = %v, want ErrAssignExists", err)
	}
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: 424242, SlotID: f.slots[1]}, nil, nil); !errors.Is(err, shiftapp.ErrUnknownUser) {
		t.Errorf("unknown user = %v", err)
	}
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[1], SlotID: 424242}, nil, nil); !errors.Is(err, shiftapp.ErrUnknownSlot) {
		t.Errorf("unknown slot = %v", err)
	}
	// 移動: fromSlot から同時に外す
	from := f.slots[0]
	if _, err := svc.Add(ctx, adminActor, domain.Pair{UserID: f.users[0], SlotID: f.slots[1]}, &from, nil); err != nil {
		t.Fatalf("move: %v", err)
	}
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM assignments WHERE user_id = $1`, f.users[0]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("assignments after move = %d, want 1", n)
	}
}

// 計算の途中で落ちて残った running は、10 分たてば次の実行を妨げない。新しい running は妨げる。
func TestCrashedRunDoesNotBlockForever(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var old int
	if err := f.pool.QueryRow(ctx, `INSERT INTO assignment_runs (status, started_at, options) VALUES ('running', $1, '{}') RETURNING id`,
		f.clk.Now().Add(-9*time.Minute)).Scan(&old); err != nil {
		t.Fatal(err)
	}
	svc := newService(f, &fakeSolver{})
	opts := domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: domain.RunModeFill}
	if _, err := svc.Start(ctx, adminActor, opts); !errors.Is(err, shiftapp.ErrRunAlreadyActive) {
		t.Fatalf("start next to a recent run = %v, want ErrRunAlreadyActive", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE assignment_runs SET started_at = $2 WHERE id = $1`, old, f.clk.Now().Add(-11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	run, err := svc.Start(ctx, adminActor, opts)
	if err != nil {
		t.Fatalf("start next to a crashed run: %v", err)
	}
	waitRun(t, f, run.ID)
	r, err := svc.Store.GetRun(ctx, old)
	if err != nil || r.Status != "failed" || r.DepartmentID != nil {
		t.Errorf("crashed run = %+v, %v; want failed without a department", r, err)
	}
}

// サーバーを止めると、動いている実行は failed になり、そのあとは始められない。
func TestServeStopsRunningSolver(t *testing.T) {
	f := setup(t)
	svc := newService(f, &fakeSolver{gate: make(chan struct{})})
	opts := domain.RunOptions{TimeLimitSeconds: 5, DepartmentID: f.dept, Mode: domain.RunModeFill}
	run, err := svc.Start(context.Background(), adminActor, opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.Serve(ctx)
	if r, err := svc.Store.GetRun(context.Background(), run.ID); err != nil || r.Status != "failed" {
		t.Errorf("run after stop = %+v, %v; want failed", r, err)
	}
	if _, err := svc.Start(context.Background(), adminActor, opts); !errors.Is(err, shiftapp.ErrRunAlreadyActive) {
		t.Errorf("start after stop = %v, want refusal", err)
	}
}
