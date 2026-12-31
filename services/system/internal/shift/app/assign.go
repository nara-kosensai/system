package app

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// AssignService は割り当て（シフトの自動割り当て・手動の編集・公開）のユースケース（旧 Hono の assign/routes.ts と store.ts の写し）。
// 規則は旧と同じ。書き込みは必ず 1 つのトランザクションにし、版（If-Match）の照合と書き込みは同じトランザクションの中で行う。

// Solver は割り当てのソルバー（HiGHS）。実装は adapter/out/highs。
type Solver interface {
	Solve(ctx context.Context, in domain.SolveInput, o domain.SolveOptions) (domain.SolveResult, error)
}

// 割り当ての操作のエラー。API の error の値は、ハンドラーが選ぶ。
var (
	ErrAssignStale      = errors.New("shift: assign version is stale")
	ErrUnknownUser      = errors.New("shift: assign unknown user")
	ErrUnknownSlot      = errors.New("shift: assign unknown slot")
	ErrDoubleBooked     = errors.New("shift: assign double booked")
	ErrAssignExists     = errors.New("shift: assign already exists")
	ErrRunAlreadyActive = errors.New("shift: a run is already running")
)

// 割り当ての書き込みを直列にするためのロックの鍵（旧 Hono と同じ鍵の名前。公開は旧と共通にする）
const (
	lockPublish = "shift_publish"
	lockAssign  = "shift_assign"
	lockRun     = "assign_run"
)

// AssignStore は割り当ての永続化。実装は adapter/out/pg（旧 Drizzle の表をそのまま読み書きする）。
// 読みは Store（希望・受付設定の読み）と合わせて使う。
type AssignStore interface {
	Store
	// SolveSlots は全部の枠（対象の日かどうかは問わない）
	SolveSlots(ctx context.Context) ([]domain.SolveSlot, error)
	// SolveUsers は全部の人と所属（割り当ての入力）
	SolveUsers(ctx context.Context) ([]domain.SolveUser, error)
	SolveAvailabilities(ctx context.Context) ([]domain.SolveAvailability, error)
	// Assignments は今の割り当て（slot・user の順）
	Assignments(ctx context.Context) ([]domain.Assignment, error)
	// Published は公開版。departmentID があればその部門だけ
	Published(ctx context.Context, departmentID *int) ([]domain.PublishedShift, error)
	// DepartmentRows は部門の枠（合同の持ち場の枠を含む）の今の割り当て。持ち場の名前つき
	DepartmentRows(ctx context.Context, departmentID int) ([]domain.PublishedShift, error)
	// Unconfirmed は公開後の変更をまだ確認していない人（部門ごと）
	Unconfirmed(ctx context.Context) ([]UnconfirmedChange, error)
	// LatestRun は部門の最後の実行（departmentID が nil なら全部）
	LatestRun(ctx context.Context, departmentID *int) (*domain.Run, error)
	GetRun(ctx context.Context, id int) (*domain.Run, error)

	// Lock は同じ鍵の取り合いを、トランザクションの終わりまで直列にする（pg_advisory_xact_lock）
	Lock(ctx context.Context, key string) error
	// HasRunningRun は running の実行があるか
	HasRunningRun(ctx context.Context) (bool, error)
	InsertRun(ctx context.Context, startedBy int, o domain.RunOptions) (domain.Run, error)
	UpdateRun(ctx context.Context, id int, p RunPatch) error
	// FailStaleRuns は started_at が cutoff より前の running を failed にする
	FailStaleRuns(ctx context.Context, cutoff time.Time) error
	// ClaimProposal は適用を待つ案を閉じて返す（適用か破棄をしたあとや、案がなければ ok=false）
	ClaimProposal(ctx context.Context, id int) (*domain.Run, bool, error)
	// CloseProposal は案を捨てる。閉じられたなら true
	CloseProposal(ctx context.Context, id int) (bool, error)
	// ApplyAssignments は案の増減を書く（手で入れた人と公開済みの人は消さない）
	ApplyAssignments(ctx context.Context, add, remove []domain.Pair) error

	// InsertManual は手で入れる（固定で入れる）。既にあれば false
	InsertManual(ctx context.Context, p domain.Pair) (bool, error)
	// DeleteAssignment は割り当てを外し、外したものを返す（なければ nil）
	DeleteAssignment(ctx context.Context, p domain.Pair) (*domain.Assignment, error)
	// SetLocked は固定・固定の解除。割り当てがなければ false
	SetLocked(ctx context.Context, p domain.Pair, locked bool) (bool, error)

	// SetDepartmentStatus は部門の枠の割り当ての状態を from から to に変える（確定・確定の解除）
	SetDepartmentStatus(ctx context.Context, departmentID int, from, to string) error
	// ReplacePublished は部門の公開版を rows に置き換える
	ReplacePublished(ctx context.Context, departmentID int, rows []domain.PublishedShift) error
	// Unpublish は部門の公開版を消し、消した人と枠を返す
	Unpublish(ctx context.Context, departmentID int) ([]domain.Pair, error)
	// DeleteOpenChange は本人が確認していない変更を消す。消したものがあれば found と、その before を返す
	DeleteOpenChange(ctx context.Context, userID, slotID int) (found bool, before *domain.ShiftAt, err error)
	// InsertChange は公開後の変更を残す
	InsertChange(ctx context.Context, c domain.ShiftChange) error
	// SetPublishedAt は本人に見えるシフトの「最終更新」を書く
	SetPublishedAt(ctx context.Context, at time.Time) error
}

// UnconfirmedChange は確認していない変更（人 × 部門）。
type UnconfirmedChange struct{ UserID, DepartmentID int }

// RunPatch は実行の行の更新。nil の項目は変えない。
type RunPatch struct {
	Status   *string
	Phase    *string
	Result   *domain.RunSummary
	Error    *string
	Proposal *domain.Proposal
}

// AssignService は割り当てのユースケース。
type AssignService struct {
	Store  AssignStore
	Runner tx.Runner
	Audit  auditport.Recorder
	Clock  clock.Clock
	Outbox outbox.Publisher
	Solver Solver
	Log    *slog.Logger
	// jobs は実行（runner）の goroutine の管理（assign_run.go）
	jobs runJobs
}

// assignSnapshot は1回の操作で読んだ、割り当ての材料。
type assignSnapshot struct {
	// in は対象の日の枠だけを持つ（旧 loadSolveInput）
	in          domain.SolveInput
	allSlots    []domain.SolveSlot
	posts       []domain.PostScope
	assignments []domain.Assignment
}

// snapshot は割り当ての材料を読む（旧 loadSolveInput と listAssignments・listPosts・listSlots）。
func (s *AssignService) snapshot(ctx context.Context) (assignSnapshot, error) {
	sc, _, err := loadScopeContext(ctx, s.Store)
	if err != nil {
		return assignSnapshot{}, err
	}
	users, err := s.Store.SolveUsers(ctx)
	if err != nil {
		return assignSnapshot{}, err
	}
	posts, err := s.Store.Posts(ctx)
	if err != nil {
		return assignSnapshot{}, err
	}
	all, err := s.Store.SolveSlots(ctx)
	if err != nil {
		return assignSnapshot{}, err
	}
	avs, err := s.Store.SolveAvailabilities(ctx)
	if err != nil {
		return assignSnapshot{}, err
	}
	assigns, err := s.Store.Assignments(ctx)
	if err != nil {
		return assignSnapshot{}, err
	}
	targeted := []domain.SolveSlot{}
	for _, sl := range all {
		if domain.IsSlotTargeted(sc, sl.DepartmentID, sl.PostID, time.UnixMilli(sl.Start)) {
			targeted = append(targeted, sl)
		}
	}
	locked := []domain.Pair{}
	for _, a := range assigns {
		if a.Locked || a.Status == "confirmed" {
			locked = append(locked, a.Pair())
		}
	}
	return assignSnapshot{
		in:       domain.SolveInput{Users: users, Posts: posts, Slots: targeted, Availabilities: avs, Locked: locked},
		allSlots: all, posts: posts, assignments: assigns,
	}, nil
}

// pairs は今の割り当ての組（順は assignments の順）。
func pairsOf(as []domain.Assignment) []domain.Pair {
	out := make([]domain.Pair, 0, len(as))
	for _, a := range as {
		out = append(out, a.Pair())
	}
	return out
}

// version は部門の今の版（旧 versionOf）。
func (sn assignSnapshot) version(departmentID int) string {
	return domain.DepartmentVersion(departmentID, sn.posts, sn.allSlots, pairsOf(sn.assignments))
}

// stale は If-Match の版が今と違うか。付いていなければ照合しない（旧 isStale）。
func (sn assignSnapshot) stale(ifMatch *string) bool {
	if ifMatch == nil {
		return false
	}
	dept, ok := domain.VersionDepartment(*ifMatch)
	return !ok || sn.version(dept) != *ifMatch
}

// nextVersion は書いたあとの版（If-Match の部門の版）。If-Match がなければ nil（旧 nextVersion）。
func (sn assignSnapshot) nextVersion(ifMatch *string) *string {
	if ifMatch == nil {
		return nil
	}
	dept, ok := domain.VersionDepartment(*ifMatch)
	if !ok {
		return nil
	}
	v := sn.version(dept)
	return &v
}

// DepartmentExists は部門があるか（旧 listDepartments の確かめ）。
func (s *AssignService) DepartmentExists(ctx context.Context, id int) (bool, error) {
	_, ok, err := s.departmentExists(ctx, id)
	return ok, err
}

// departmentExists は部門の名前と、あるかどうか。
func (s *AssignService) departmentExists(ctx context.Context, id int) (string, bool, error) {
	ds, err := s.Store.Departments(ctx)
	if err != nil {
		return "", false, err
	}
	for _, d := range ds {
		if d.ID == id {
			return d.Name, true, nil
		}
	}
	return "", false, nil
}

// Board は画面の割り当ての表（旧 GET /assign/board）。
type Board struct {
	Assignments    []domain.Assignment
	Published      []domain.PublishedShift
	Unconfirmed    []UnconfirmedChange
	ExcludedSlots  []int
	Availabilities []domain.SolveAvailability
	Versions       map[int]string
}

// Board は割り当ての表を読む。
func (s *AssignService) Board(ctx context.Context) (Board, error) {
	sn, err := s.snapshot(ctx)
	if err != nil {
		return Board{}, err
	}
	published, err := s.Store.Published(ctx, nil)
	if err != nil {
		return Board{}, err
	}
	unconfirmed, err := s.Store.Unconfirmed(ctx)
	if err != nil {
		return Board{}, err
	}
	out := Board{Assignments: sn.assignments, Published: published, Unconfirmed: unconfirmed,
		ExcludedSlots: excluded(sn), Versions: map[int]string{}}
	for _, a := range sn.in.Availabilities {
		if a.Type != "ok" {
			out.Availabilities = append(out.Availabilities, a)
		}
	}
	for _, p := range sn.posts {
		for _, d := range domain.PostDepartmentIDs(p) {
			out.Versions[d] = sn.version(d)
		}
	}
	return out, nil
}

// State は現在の割り当て・不足・制約違反（旧 GET /assign）。
type State struct {
	Assignments   []domain.Assignment
	Published     []domain.PublishedShift
	ExcludedSlots []int
	Shortages     []domain.Shortage
	Violations    []domain.Violation
}

// State は現在の割り当ての状態を読む。
func (s *AssignService) State(ctx context.Context) (State, error) {
	sn, err := s.snapshot(ctx)
	if err != nil {
		return State{}, err
	}
	published, err := s.Store.Published(ctx, nil)
	if err != nil {
		return State{}, err
	}
	pairs := pairsOf(sn.assignments)
	return State{
		Assignments:   sn.assignments,
		Published:     published,
		ExcludedSlots: excluded(sn),
		Shortages:     domain.FindShortages(sn.in.Slots, pairs),
		Violations:    domain.FindViolations(sn.in, pairs),
	}, nil
}

// excluded は対象の日でない枠（画面には出さない）の ID。
func excluded(sn assignSnapshot) []int {
	targeted := map[int]bool{}
	for _, s := range sn.in.Slots {
		targeted[s.ID] = true
	}
	out := []int{}
	for _, s := range sn.allSlots {
		if !targeted[s.ID] {
			out = append(out, s.ID)
		}
	}
	return out
}

// Confirm は部門の割り当てを公開版にする（旧 POST /assign/confirm）。件数（予定が変わった人）を返す。
// ErrUnknownDepartment・ErrAssignStale のときは何も書かない。
func (s *AssignService) Confirm(ctx context.Context, actor Actor, departmentID int, ifMatch *string) (int, error) {
	var count int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.lockPublication(ctx); err != nil {
			return err
		}
		name, ok, err := s.departmentExists(ctx, departmentID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrUnknownDepartment
		}
		// 見ていない変更を公開しない
		sn, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		if sn.stale(ifMatch) {
			return ErrAssignStale
		}
		if err := s.Store.SetDepartmentStatus(ctx, departmentID, "draft", "confirmed"); err != nil {
			return err
		}
		current, err := s.Store.DepartmentRows(ctx, departmentID)
		if err != nil {
			return err
		}
		before, err := s.Store.Published(ctx, &departmentID)
		if err != nil {
			return err
		}
		changes := domain.DiffPublication(before, current)
		count = len(domain.PeopleOf(changes))
		if len(changes) > 0 {
			if err := s.Store.ReplacePublished(ctx, departmentID, current); err != nil {
				return err
			}
			initial := len(before) == 0
			if !initial {
				if err := s.recordChanges(ctx, changes); err != nil {
					return err
				}
			}
			if err := s.Store.SetPublishedAt(ctx, s.now()); err != nil {
				return err
			}
			if err := s.Outbox.Publish(ctx, domain.TopicShiftPublished, uuid.New(),
				domain.PublishedEvent(initial, name, changes)); err != nil {
				return err
			}
		}
		return s.record(ctx, actor, "assign.confirm", "assignments", "",
			map[string]any{"before": nil, "after": map[string]any{"count": count, "departmentId": departmentID}})
	})
	return count, err
}

// lockPublication は公開と、割り当ての編集・案の適用を直列にする（版を照合したあとに入った変更を公開しない）。
// 順はいつも公開 → 割り当て。割り当てだけのロックを取る処理は公開のロックを取らないので、互いに待ち合わない。
func (s *AssignService) lockPublication(ctx context.Context) error {
	if err := s.Store.Lock(ctx, lockPublish); err != nil {
		return err
	}
	return s.Store.Lock(ctx, lockAssign)
}

// Unconfirm は部門の公開を解除する（旧 POST /assign/unconfirm）。見えなくなった人数を返す。
func (s *AssignService) Unconfirm(ctx context.Context, actor Actor, departmentID int) (int, error) {
	var count int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.lockPublication(ctx); err != nil {
			return err
		}
		if _, ok, err := s.departmentExists(ctx, departmentID); err != nil {
			return err
		} else if !ok {
			return domain.ErrUnknownDepartment
		}
		if err := s.Store.SetDepartmentStatus(ctx, departmentID, "confirmed", "draft"); err != nil {
			return err
		}
		rows, err := s.Store.Unpublish(ctx, departmentID)
		if err != nil {
			return err
		}
		// 見えなくなった予定の「変更」も、確認を求めない
		for _, r := range rows {
			if _, _, err := s.Store.DeleteOpenChange(ctx, r.UserID, r.SlotID); err != nil {
				return err
			}
		}
		count = distinctUsers(rows)
		return s.record(ctx, actor, "assign.unconfirm", "assignments", "",
			map[string]any{"before": nil, "after": map[string]any{"count": count, "departmentId": departmentID}})
	})
	return count, err
}

// distinctUsers は組の中の人の数（同じ人は1人）。
func distinctUsers(ps []domain.Pair) int {
	seen := map[int]bool{}
	for _, p := range ps {
		seen[p.UserID] = true
	}
	return len(seen)
}

// recordChanges は公開後の変更を残す（旧 recordChanges）。未確認の変更が残っていれば、その前の予定からの変更にまとめる。
func (s *AssignService) recordChanges(ctx context.Context, changes []domain.ShiftChange) error {
	for _, c := range changes {
		found, saved, err := s.Store.DeleteOpenChange(ctx, c.UserID, c.SlotID)
		if err != nil {
			return err
		}
		before := c.Before
		if found {
			before = saved
		}
		// 元の予定に戻ったなら、伝えることはない
		var same bool
		if before != nil && c.After != nil {
			same = domain.SameShift(*before, *c.After)
		} else {
			same = before == nil && c.After == nil
		}
		if same {
			continue
		}
		if err := s.Store.InsertChange(ctx, domain.ShiftChange{
			UserID: c.UserID, SlotID: c.SlotID, DepartmentID: c.DepartmentID, Before: before, After: c.After,
		}); err != nil {
			return err
		}
	}
	return nil
}

// AddResult は手動の追加の結果。
type AddResult struct {
	Warnings []domain.Violation
	// Version は If-Match があったときの、書いたあとの版
	Version *string
}

// Add は手で入れる（旧 POST /assign/assignments）。警告つきで許し、同じ人の時間が重なる枠には入れない。
// fromSlotID があれば、その枠から同時に外す（移動）。
func (s *AssignService) Add(ctx context.Context, actor Actor, p domain.Pair, fromSlotID *int, ifMatch *string) (AddResult, error) {
	var out AddResult
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, lockAssign); err != nil {
			return err
		}
		sn, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		if sn.stale(ifMatch) {
			return ErrAssignStale
		}
		if !hasUser(sn.in.Users, p.UserID) {
			return ErrUnknownUser
		}
		target, ok := findSlot(sn.in.Slots, p.SlotID)
		if !ok {
			return ErrUnknownSlot
		}
		for _, a := range sn.assignments {
			if a.UserID != p.UserID || a.SlotID == p.SlotID || (fromSlotID != nil && a.SlotID == *fromSlotID) {
				continue
			}
			if other, ok := findSlot(sn.in.Slots, a.SlotID); ok && domain.Overlaps(other, target) {
				return ErrDoubleBooked
			}
		}
		inserted, err := s.Store.InsertManual(ctx, p)
		if err != nil {
			return err
		}
		if !inserted {
			return ErrAssignExists
		}
		if fromSlotID != nil {
			moved, err := s.Store.DeleteAssignment(ctx, domain.Pair{UserID: p.UserID, SlotID: *fromSlotID})
			if err != nil {
				return err
			}
			action := "assign.add"
			var before any
			if moved != nil {
				action = "assign.move"
				before = assignmentMap(*moved)
			}
			if err := s.recordUser(ctx, actor, action, p.UserID, map[string]any{"before": before, "after": p}); err != nil {
				return err
			}
		} else if err := s.recordUser(ctx, actor, "assign.add", p.UserID, map[string]any{"before": nil, "after": p}); err != nil {
			return err
		}
		after, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		for _, v := range domain.FindViolations(sn.in, pairsOf(after.assignments)) {
			if v.SlotID == p.SlotID && (v.UserID == p.UserID || v.Reason == domain.ReasonOverCapacity) {
				out.Warnings = append(out.Warnings, v)
			}
		}
		out.Version = after.nextVersion(ifMatch)
		return nil
	})
	if out.Warnings == nil {
		out.Warnings = []domain.Violation{}
	}
	return out, err
}

// Remove は割り当てを外す（旧 DELETE /assign/assignments/:userId/:slotId）。公開済みでも外せる（次に公開するまで本人の画面は変わらない）。
func (s *AssignService) Remove(ctx context.Context, actor Actor, p domain.Pair, ifMatch *string) (*string, error) {
	var version *string
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, lockAssign); err != nil {
			return err
		}
		sn, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		if sn.stale(ifMatch) {
			return ErrAssignStale
		}
		row, err := s.Store.DeleteAssignment(ctx, p)
		if err != nil {
			return err
		}
		if row == nil {
			return domain.ErrNotFound
		}
		if err := s.recordUser(ctx, actor, "assign.remove", p.UserID, map[string]any{"before": assignmentMap(*row), "after": nil}); err != nil {
			return err
		}
		after, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		version = after.nextVersion(ifMatch)
		return nil
	})
	return version, err
}

// SetLocked は割り当てを固定する・固定を解く（旧 PUT .../lock）。
func (s *AssignService) SetLocked(ctx context.Context, actor Actor, p domain.Pair, locked bool) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, lockAssign); err != nil {
			return err
		}
		ok, err := s.Store.SetLocked(ctx, p, locked)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		action := "assign.unlock"
		if locked {
			action = "assign.lock"
		}
		return s.recordUser(ctx, actor, action, p.UserID, map[string]any{"before": nil, "after": p})
	})
}

// ApplyOutcome は案の適用の結果。
type ApplyOutcome int

const (
	ApplyOK ApplyOutcome = iota
	ApplyNotFound
	// ApplyStale は案を作ったあとに変わっていた。案は捨てられている
	ApplyStale
)

// Apply は案を適用する（旧 POST /assign/run/:id/apply）。案を作ったあとに枠・割り当て・希望が変わっていたら、案を捨てて ApplyStale。
// 案の確認と書き込みは 1 つのトランザクションで行う（二重の送信は、1 つだけ通る）。
func (s *AssignService) Apply(ctx context.Context, actor Actor, runID int) (ApplyOutcome, error) {
	out := ApplyNotFound
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, lockAssign); err != nil {
			return err
		}
		run, ok, err := s.Store.ClaimProposal(ctx, runID)
		if err != nil {
			return err
		}
		if !ok || run.DepartmentID == nil {
			out = ApplyNotFound
			return nil
		}
		// 案は閉じた（適用か破棄）。以下で照合が外れたら、閉じた状態を残すために正常に返す
		prop := *run.Proposal
		sn, err := s.snapshot(ctx)
		if err != nil {
			return err
		}
		removed := map[domain.Pair]bool{}
		for _, p := range prop.Remove {
			removed[p] = true
		}
		added := map[domain.Pair]bool{}
		for _, p := range prop.Add {
			added[p] = true
		}
		users := map[int]bool{}
		for _, u := range sn.in.Users {
			users[u.ID] = true
		}
		// 部門の版だけでは、ほかの部門の割り当てと、希望・所属の変化が分からない
		next := []domain.Pair{}
		for _, a := range sn.assignments {
			if !removed[a.Pair()] {
				next = append(next, a.Pair())
			}
		}
		next = append(next, prop.Add...)
		broken := false
		for _, v := range domain.FindViolations(sn.in, next) {
			if added[v.Pair] {
				broken = true
				break
			}
		}
		unknown := false
		for _, p := range prop.Add {
			if !users[p.UserID] {
				unknown = true
				break
			}
		}
		if sn.version(*run.DepartmentID) != prop.Version || broken || unknown {
			out = ApplyStale
			return nil
		}
		if err := s.Store.ApplyAssignments(ctx, prop.Add, prop.Remove); err != nil {
			return err
		}
		out = ApplyOK
		return s.record(ctx, actor, "assign.run", "assignments", "",
			map[string]any{"before": nil, "after": run.Result})
	})
	return out, err
}

// LatestRunOf は部門の最後の実行（nil なら全部門）。
func (s *AssignService) LatestRunOf(ctx context.Context, departmentID *int) (*domain.Run, error) {
	return s.Store.LatestRun(ctx, departmentID)
}

// Discard は案を捨てる（旧 DELETE /assign/run/:id/proposal）。閉じた案がなければ false。
func (s *AssignService) Discard(ctx context.Context, runID int) (bool, error) {
	return s.Store.CloseProposal(ctx, runID)
}

// record は操作履歴を書く（呼び出し元のトランザクションに入る）。
func (s *AssignService) record(ctx context.Context, actor Actor, action, kind, id string, changes map[string]any) error {
	return recordEvent(ctx, s.Audit, actor, action, kind, id, changes)
}

// recordUser は人の割り当ての操作履歴（旧 target の user:ID）。
func (s *AssignService) recordUser(ctx context.Context, actor Actor, action string, userID int, changes map[string]any) error {
	return s.record(ctx, actor, action, "user", strconv.Itoa(userID), changes)
}

func (s *AssignService) now() time.Time {
	if s.Clock == nil {
		return time.Now()
	}
	return s.Clock.Now()
}

func hasUser(us []domain.SolveUser, id int) bool {
	for _, u := range us {
		if u.ID == id {
			return true
		}
	}
	return false
}

func findSlot(ss []domain.SolveSlot, id int) (domain.SolveSlot, bool) {
	for _, s := range ss {
		if s.ID == id {
			return s, true
		}
	}
	return domain.SolveSlot{}, false
}

// assignmentMap は割り当ての行（旧 assignments の行の JSON と同じキー）。
func assignmentMap(a domain.Assignment) map[string]any {
	return map[string]any{"userId": a.UserID, "slotId": a.SlotID, "source": a.Source, "locked": a.Locked, "status": a.Status}
}
