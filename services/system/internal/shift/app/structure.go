package app

import (
	"context"
	"strconv"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// StructureService は部門・課・班・持ち場・枠の設定（管理者）。旧 Hono の admin の routes.ts と store.ts の写し（16-FR-20）。
// 規則（名前の重複、所属者や枠がある部門・持ち場の削除、重なる枠）と操作履歴は Hono と同じ。

// Unit は部門の中の課・班（旧 department_units）。
type Unit struct {
	ID           int
	DepartmentID int
	Name         string
}

// Post は持ち場（旧 posts と post_members・post_departments）。メンバーは制限ありの持ち場だけ持つ。
type Post struct {
	ID                  int
	DepartmentID        int
	Name                string
	Restricted          bool
	MemberIDs           []int
	SharedDepartmentIDs []int
}

// SlotRecord は枠の行（旧 shift_slots）。
type SlotRecord struct {
	ID           int
	DepartmentID int
	PostID       int
	StartsAt     time.Time
	EndsAt       time.Time
	MinPeople    int
	MaxPeople    int
}

// SlotInput は作る枠。持ち場の部門は持ち場から決める。
type SlotInput struct {
	DepartmentID int
	PostID       int
	StartsAt     time.Time
	EndsAt       time.Time
	MinPeople    int
	MaxPeople    int
}

// MyShift は本人の確定済みのシフト（旧 myShifts の1件）。部門・持ち場の名前は、見つからなければ空。
type MyShift struct {
	SlotID     int
	StartsAt   time.Time
	EndsAt     time.Time
	Department string
	PostID     int
	Post       string
}

// ShiftChangeAt は変わる前・変わった後の予定（shift_changes の before・after。旧 Hono が書く JSON の形）。
type ShiftChangeAt struct {
	PostID   int       `json:"postId"`
	Post     string    `json:"post"`
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
}

// ShiftChange は公開後に変わった予定。Before が nil なら追加、After が nil なら取り消し。
type ShiftChange struct {
	ID            int
	Before, After *ShiftChangeAt
}

// MyShifts は本人のシフトと、公開した日時（まだなら nil）、まだ確認していない変更。
type MyShifts struct {
	Shifts      []MyShift
	PublishedAt *time.Time
	Changes     []ShiftChange
}

// StructureStore は部門・課・班・持ち場・枠の永続化。実装は adapter/out/pg（旧 Drizzle の表をそのまま読み書きする）。
// 一覧は旧 Hono と同じ並びで返す。
type StructureStore interface {
	Departments(ctx context.Context) ([]Department, error)
	InsertDepartment(ctx context.Context, name string) (Department, error)
	RenameDepartment(ctx context.Context, id int, name string) (Department, error)
	// DepartmentInUse は所属者か枠がある部門
	DepartmentInUse(ctx context.Context, id int) (bool, error)
	// DeleteDepartment は部門の受付設定を消してから部門を消す（課・班・持ち場などは外部キーで一緒に消える）
	DeleteDepartment(ctx context.Context, id int) error
	Units(ctx context.Context) ([]Unit, error)
	InsertUnit(ctx context.Context, departmentID int, name string) (Unit, error)
	RenameUnit(ctx context.Context, id int, name string) (Unit, error)
	UnitInUse(ctx context.Context, id int) (bool, error)
	DeleteUnit(ctx context.Context, id int) error
	PostRows(ctx context.Context) ([]Post, error)
	InsertPost(ctx context.Context, departmentID int, name string, restricted bool) (int, error)
	UpdatePost(ctx context.Context, id int, name string, restricted bool) error
	// SetPostLinks は持ち場のメンバーと合同の部門を置き換える。制限なしの持ち場はメンバーを持たない。
	SetPostLinks(ctx context.Context, p Post) error
	PostHasSlots(ctx context.Context, id int) (bool, error)
	// DeletePost は持ち場の受付設定を消してから持ち場を消す
	DeletePost(ctx context.Context, id int) error
	// CountMembersIn は userIDs のうち、deptIDs のどれかに所属する人の数
	CountMembersIn(ctx context.Context, userIDs []int, deptIDs []int) (int, error)
	SlotRows(ctx context.Context) ([]SlotRecord, error)
	InsertSlots(ctx context.Context, inputs []SlotInput) ([]SlotRecord, error)
	UpdateSlot(ctx context.Context, id int, b domain.SlotBody) (SlotRecord, error)
	DeleteSlot(ctx context.Context, id int) error
	// DeleteDepartmentSlots は部門の枠をすべて消す（割り当ても一緒に消える）。消した数を返す
	DeleteDepartmentSlots(ctx context.Context, departmentID int) (int, error)
	MyConfirmedShifts(ctx context.Context, userID int) ([]MyShift, error)
	// MyShiftChanges は本人がまだ確認していない変更
	MyShiftChanges(ctx context.Context, userID int) ([]ShiftChange, error)
	// AckShiftChanges は本人の変更を確認済みにする。ほかの人のもの・確認済みのものは変えない
	AckShiftChanges(ctx context.Context, userID int, ids []int) error
	// PublishedAt は公開した日時（まだなら nil）
	PublishedAt(ctx context.Context) (*time.Time, error)
}

// StructureService は設定の操作をまとめる。
type StructureService struct {
	Store  StructureStore
	Runner tx.Runner
	Audit  auditport.Recorder
}

// ListDepartments は部門の一覧。
func (s *StructureService) ListDepartments(ctx context.Context) ([]Department, error) {
	return s.Store.Departments(ctx)
}

// CreateDepartment は部門を作る（既定の持ち場「全体」も一緒に作る）。同じ名前があれば ErrNameTaken。
func (s *StructureService) CreateDepartment(ctx context.Context, actor Actor, name string) (Department, error) {
	var out Department
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		if _, dup := deptNamed(depts, name); dup {
			return domain.ErrNameTaken
		}
		out, err = s.Store.InsertDepartment(ctx, name)
		if err != nil {
			return err
		}
		if _, err := s.Store.InsertPost(ctx, out.ID, "全体", false); err != nil {
			return err
		}
		return s.record(ctx, actor, "department.create", "department", strconv.Itoa(out.ID),
			map[string]any{"before": nil, "after": deptMap(out)})
	})
	return out, err
}

// RenameDepartment は部門の名前を変える。部門がなければ ErrNotFound、同じ名前が他にあれば ErrNameTaken。
func (s *StructureService) RenameDepartment(ctx context.Context, actor Actor, id int, name string) (Department, error) {
	var out Department
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		before, ok := deptByID(depts, id)
		if !ok {
			return domain.ErrNotFound
		}
		if other, dup := deptNamed(depts, name); dup && other.ID != id {
			return domain.ErrNameTaken
		}
		out, err = s.Store.RenameDepartment(ctx, id, name)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "department.update", "department", strconv.Itoa(id),
			map[string]any{"before": deptMap(before), "after": deptMap(out)})
	})
	return out, err
}

// DeleteDepartment は部門を消す。所属者か枠があれば ErrInUse。
func (s *StructureService) DeleteDepartment(ctx context.Context, actor Actor, id int) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		before, ok := deptByID(depts, id)
		if !ok {
			return domain.ErrNotFound
		}
		inUse, err := s.Store.DepartmentInUse(ctx, id)
		if err != nil {
			return err
		}
		if inUse {
			return domain.ErrInUse
		}
		if err := s.Store.DeleteDepartment(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, actor, "department.delete", "department", strconv.Itoa(id),
			map[string]any{"before": deptMap(before), "after": nil})
	})
}

// ListUnits は課・班の一覧。
func (s *StructureService) ListUnits(ctx context.Context) ([]Unit, error) {
	return s.Store.Units(ctx)
}

// CreateUnit は部門に課・班を作る。部門がなければ ErrUnknownDepartment、同じ名前があれば ErrNameTaken。
func (s *StructureService) CreateUnit(ctx context.Context, actor Actor, departmentID int, name string) (Unit, error) {
	var out Unit
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		if _, ok := deptByID(depts, departmentID); !ok {
			return domain.ErrUnknownDepartment
		}
		units, err := s.Store.Units(ctx)
		if err != nil {
			return err
		}
		if _, dup := unitNamed(units, departmentID, name); dup {
			return domain.ErrNameTaken
		}
		out, err = s.Store.InsertUnit(ctx, departmentID, name)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "unit.create", "unit", strconv.Itoa(out.ID),
			map[string]any{"before": nil, "after": unitMap(out)})
	})
	return out, err
}

// RenameUnit は課・班の名前を変える。なければ ErrNotFound、同じ部門に同じ名前があれば ErrNameTaken。
func (s *StructureService) RenameUnit(ctx context.Context, actor Actor, id int, name string) (Unit, error) {
	var out Unit
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		units, err := s.Store.Units(ctx)
		if err != nil {
			return err
		}
		before, ok := unitByID(units, id)
		if !ok {
			return domain.ErrNotFound
		}
		if other, dup := unitNamed(units, before.DepartmentID, name); dup && other.ID != id {
			return domain.ErrNameTaken
		}
		out, err = s.Store.RenameUnit(ctx, id, name)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "unit.update", "unit", strconv.Itoa(id),
			map[string]any{"before": unitMap(before), "after": unitMap(out)})
	})
	return out, err
}

// DeleteUnit は課・班を消す。所属者がいれば ErrInUse。
func (s *StructureService) DeleteUnit(ctx context.Context, actor Actor, id int) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		units, err := s.Store.Units(ctx)
		if err != nil {
			return err
		}
		before, ok := unitByID(units, id)
		if !ok {
			return domain.ErrNotFound
		}
		inUse, err := s.Store.UnitInUse(ctx, id)
		if err != nil {
			return err
		}
		if inUse {
			return domain.ErrInUse
		}
		if err := s.Store.DeleteUnit(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, actor, "unit.delete", "unit", strconv.Itoa(id),
			map[string]any{"before": unitMap(before), "after": nil})
	})
}

// ListPosts は持ち場の一覧（部門で絞れる）。
func (s *StructureService) ListPosts(ctx context.Context, departmentID *int) ([]Post, error) {
	posts, err := s.Store.PostRows(ctx)
	if err != nil {
		return nil, err
	}
	out := []Post{}
	for _, p := range posts {
		if departmentID == nil || p.DepartmentID == *departmentID {
			out = append(out, p)
		}
	}
	return out, nil
}

// CreatePost は部門に持ち場を作る。部門や合同の部門がなければ ErrUnknownDepartment、
// メンバーが部門（合同を含む）の所属者でなければ ErrMemberNotInDepartment、同じ名前があれば ErrNameTaken。
func (s *StructureService) CreatePost(ctx context.Context, actor Actor, departmentID int, in domain.PostInput) (Post, error) {
	var out Post
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		if _, ok := deptByID(depts, departmentID); !ok {
			return domain.ErrUnknownDepartment
		}
		shared, err := sharedOf(depts, departmentID, in.SharedDepartmentIDs)
		if err != nil {
			return err
		}
		if err := s.checkMembers(ctx, in.MemberIDs, append([]int{departmentID}, shared...)); err != nil {
			return err
		}
		posts, err := s.Store.PostRows(ctx)
		if err != nil {
			return err
		}
		if _, dup := postNamed(posts, departmentID, in.Name, 0); dup {
			return domain.ErrNameTaken
		}
		id, err := s.Store.InsertPost(ctx, departmentID, in.Name, in.Restricted)
		if err != nil {
			return err
		}
		if err := s.Store.SetPostLinks(ctx, Post{ID: id, DepartmentID: departmentID, Restricted: in.Restricted,
			MemberIDs: in.MemberIDs, SharedDepartmentIDs: shared}); err != nil {
			return err
		}
		// 保存した形（制限なしのメンバーは残らない）で返す
		out, err = s.reloadPost(ctx, id)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "post.create", "post", strconv.Itoa(id),
			map[string]any{"before": nil, "after": postMap(out)})
	})
	return out, err
}

// UpdatePost は持ち場を変える。持ち場の部門は変えない。
// 持ち場がなければ ErrNotFound。ほかの検査と重なりは CreatePost と同じ。
func (s *StructureService) UpdatePost(ctx context.Context, actor Actor, id int, in domain.PostInput) (Post, error) {
	var out Post
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		posts, err := s.Store.PostRows(ctx)
		if err != nil {
			return err
		}
		before, ok := postByID(posts, id)
		if !ok {
			return domain.ErrNotFound
		}
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return err
		}
		shared, err := sharedOf(depts, before.DepartmentID, in.SharedDepartmentIDs)
		if err != nil {
			return err
		}
		if err := s.checkMembers(ctx, in.MemberIDs, append([]int{before.DepartmentID}, shared...)); err != nil {
			return err
		}
		if _, dup := postNamed(posts, before.DepartmentID, in.Name, id); dup {
			return domain.ErrNameTaken
		}
		if err := s.Store.UpdatePost(ctx, id, in.Name, in.Restricted); err != nil {
			return err
		}
		if err := s.Store.SetPostLinks(ctx, Post{ID: id, DepartmentID: before.DepartmentID, Restricted: in.Restricted,
			MemberIDs: in.MemberIDs, SharedDepartmentIDs: shared}); err != nil {
			return err
		}
		out, err = s.reloadPost(ctx, id)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "post.update", "post", strconv.Itoa(id),
			map[string]any{"before": postMap(before), "after": postMap(out)})
	})
	return out, err
}

// DeletePost は持ち場を消す。枠がある持ち場は ErrHasSlots。
func (s *StructureService) DeletePost(ctx context.Context, actor Actor, id int) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		posts, err := s.Store.PostRows(ctx)
		if err != nil {
			return err
		}
		before, ok := postByID(posts, id)
		if !ok {
			return domain.ErrNotFound
		}
		has, err := s.Store.PostHasSlots(ctx, id)
		if err != nil {
			return err
		}
		if has {
			return domain.ErrHasSlots
		}
		if err := s.Store.DeletePost(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, actor, "post.delete", "post", strconv.Itoa(id),
			map[string]any{"before": postMap(before), "after": nil})
	})
}

// ListSlots は枠の一覧（部門で絞れる）。
func (s *StructureService) ListSlots(ctx context.Context, departmentID *int) ([]SlotRecord, error) {
	rows, err := s.Store.SlotRows(ctx)
	if err != nil {
		return nil, err
	}
	out := []SlotRecord{}
	for _, r := range rows {
		if departmentID == nil || r.DepartmentID == *departmentID {
			out = append(out, r)
		}
	}
	return out, nil
}

// GenerateSlots は設定から枠を作る。持ち場がなければ ErrUnknownPost、件数が多すぎれば ErrTooManySlots、
// 既存の枠と重なれば ErrOverlap（何も作らない）。
func (s *StructureService) GenerateSlots(ctx context.Context, actor Actor, postIDs []int, windows []domain.Window,
	slotMinutes, minPeople, maxPeople int) ([]SlotRecord, error) {
	var out []SlotRecord
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		postIDs = uniqueInts(postIDs)
		if len(postIDs) == 0 {
			return domain.ErrUnknownPost
		}
		posts, err := s.Store.PostRows(ctx)
		if err != nil {
			return err
		}
		targets := make([]Post, 0, len(postIDs))
		for _, id := range postIDs {
			p, ok := postByID(posts, id)
			if !ok {
				return domain.ErrUnknownPost
			}
			targets = append(targets, p)
		}
		// 件数は作る前に見積もる（時間帯が長すぎる指定で、膨大な枠を作ろうとしないように）
		if domain.SlotCount(windows, slotMinutes)*len(targets) > domain.MaxGeneratedSlots {
			return domain.ErrTooManySlots
		}
		tiles := domain.TileWindows(windows, slotMinutes)
		var inputs []SlotInput
		for _, p := range targets {
			for _, w := range tiles {
				inputs = append(inputs, SlotInput{DepartmentID: p.DepartmentID, PostID: p.ID,
					StartsAt: w.StartsAt, EndsAt: w.EndsAt, MinPeople: minPeople, MaxPeople: maxPeople})
			}
		}
		existing, err := s.Store.SlotRows(ctx)
		if err != nil {
			return err
		}
		if hasOverlap(existing, inputs) {
			return domain.ErrOverlap
		}
		out, err = s.insertSlots(ctx, actor, inputs)
		return err
	})
	return out, err
}

// CopySlots は選んだ枠を、日数ずらして複製する。枠がなければ ErrNotFound、重なれば ErrOverlap。
func (s *StructureService) CopySlots(ctx context.Context, actor Actor, slotIDs []int, shiftDays []int) ([]SlotRecord, error) {
	var out []SlotRecord
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		all, err := s.Store.SlotRows(ctx)
		if err != nil {
			return err
		}
		sources := make([]SlotRecord, 0, len(slotIDs))
		for _, id := range slotIDs {
			r, ok := slotByID(all, id)
			if !ok {
				return domain.ErrNotFound
			}
			sources = append(sources, r)
		}
		var copies []SlotInput
		for _, n := range uniqueInts(shiftDays) {
			shift := time.Duration(n) * 24 * time.Hour
			for _, r := range sources {
				copies = append(copies, SlotInput{DepartmentID: r.DepartmentID, PostID: r.PostID,
					StartsAt: r.StartsAt.Add(shift), EndsAt: r.EndsAt.Add(shift),
					MinPeople: r.MinPeople, MaxPeople: r.MaxPeople})
			}
		}
		if hasOverlap(all, copies) {
			return domain.ErrOverlap
		}
		out, err = s.insertSlots(ctx, actor, copies)
		return err
	})
	return out, err
}

// UpdateSlot は枠の時間と人数を変える（部門と持ち場は変えない）。枠がなければ ErrNotFound、重なれば ErrOverlap。
func (s *StructureService) UpdateSlot(ctx context.Context, actor Actor, id int, b domain.SlotBody) (SlotRecord, error) {
	var out SlotRecord
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		all, err := s.Store.SlotRows(ctx)
		if err != nil {
			return err
		}
		before, ok := slotByID(all, id)
		if !ok {
			return domain.ErrNotFound
		}
		var others []SlotRecord
		for _, r := range all {
			if r.DepartmentID == before.DepartmentID && r.ID != id {
				others = append(others, r)
			}
		}
		if hasOverlap(others, []SlotInput{{PostID: before.PostID, StartsAt: b.StartsAt, EndsAt: b.EndsAt}}) {
			return domain.ErrOverlap
		}
		out, err = s.Store.UpdateSlot(ctx, id, b)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "slot.update", "slot", strconv.Itoa(id),
			map[string]any{"before": slotMap(before), "after": slotMap(out)})
	})
	return out, err
}

// DeleteSlot は枠を消す（割り当ても消える）。枠がなければ ErrNotFound。
func (s *StructureService) DeleteSlot(ctx context.Context, actor Actor, id int) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		all, err := s.Store.SlotRows(ctx)
		if err != nil {
			return err
		}
		before, ok := slotByID(all, id)
		if !ok {
			return domain.ErrNotFound
		}
		if err := s.Store.DeleteSlot(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, actor, "slot.delete", "slot", strconv.Itoa(id),
			map[string]any{"before": slotMap(before), "after": nil})
	})
}

// DeleteDepartmentSlots は部門の枠をすべて消す。消した数を返す（0 件なら操作履歴に残さない）。
func (s *StructureService) DeleteDepartmentSlots(ctx context.Context, actor Actor, departmentID int) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.Store.DeleteDepartmentSlots(ctx, departmentID)
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		return s.record(ctx, actor, "slot.delete", "slots", "",
			map[string]any{"before": nil, "after": map[string]any{"departmentId": departmentID, "count": n}})
	})
	return n, err
}

// CreateSlot は持ち場に枠を1件作る（旧 POST /api/admin/slots）。持ち場がなければ ErrUnknownPost、同じ持ち場の枠と重なれば ErrOverlap。
func (s *StructureService) CreateSlot(ctx context.Context, actor Actor, postID int, b domain.SlotBody) (SlotRecord, error) {
	var out SlotRecord
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		posts, err := s.Store.PostRows(ctx)
		if err != nil {
			return err
		}
		p, ok := postByID(posts, postID)
		if !ok {
			return domain.ErrUnknownPost
		}
		existing, err := s.Store.SlotRows(ctx)
		if err != nil {
			return err
		}
		in := SlotInput{DepartmentID: p.DepartmentID, PostID: postID, StartsAt: b.StartsAt, EndsAt: b.EndsAt,
			MinPeople: b.MinPeople, MaxPeople: b.MaxPeople}
		if hasOverlap(existing, []SlotInput{in}) {
			return domain.ErrOverlap
		}
		created, err := s.insertSlots(ctx, actor, []SlotInput{in})
		if err != nil {
			return err
		}
		out = created[0]
		return nil
	})
	return out, err
}

// MyShifts は本人の公開済みのシフト（編集中の割り当ては出さない）と、公開した日時。
func (s *StructureService) MyShifts(ctx context.Context, userID int) (MyShifts, error) {
	shifts, err := s.Store.MyConfirmedShifts(ctx, userID)
	if err != nil {
		return MyShifts{}, err
	}
	published, err := s.Store.PublishedAt(ctx)
	if err != nil {
		return MyShifts{}, err
	}
	changes, err := s.Store.MyShiftChanges(ctx, userID)
	if err != nil {
		return MyShifts{}, err
	}
	return MyShifts{Shifts: shifts, PublishedAt: published, Changes: changes}, nil
}

// AckShiftChanges は本人が見た変更を確認済みにする。
func (s *StructureService) AckShiftChanges(ctx context.Context, userID int, ids []int) error {
	return s.Store.AckShiftChanges(ctx, userID, ids)
}

// insertSlots は枠を作って操作履歴に残す。作るものがなければ何もしない（旧 createSlots と同じ）。
func (s *StructureService) insertSlots(ctx context.Context, actor Actor, inputs []SlotInput) ([]SlotRecord, error) {
	if len(inputs) == 0 {
		return []SlotRecord{}, nil
	}
	created, err := s.Store.InsertSlots(ctx, inputs)
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, actor, "slot.create", "slots", "",
		map[string]any{"before": nil, "after": map[string]any{"count": len(created)}}); err != nil {
		return nil, err
	}
	return created, nil
}

// checkMembers はメンバーが、持ち場の部門（合同を含む）の所属者かを確かめる。
func (s *StructureService) checkMembers(ctx context.Context, members []int, deptIDs []int) error {
	if len(members) == 0 {
		return nil
	}
	n, err := s.Store.CountMembersIn(ctx, members, deptIDs)
	if err != nil {
		return err
	}
	if n != len(members) {
		return domain.ErrMemberNotInDepartment
	}
	return nil
}

func (s *StructureService) reloadPost(ctx context.Context, id int) (Post, error) {
	posts, err := s.Store.PostRows(ctx)
	if err != nil {
		return Post{}, err
	}
	p, ok := postByID(posts, id)
	if !ok {
		return Post{}, domain.ErrNotFound
	}
	return p, nil
}

// record は操作履歴に残す。呼び出し元のトランザクションに入る。
func (s *StructureService) record(ctx context.Context, actor Actor, action, kind, id string, changes map[string]any) error {
	return recordEvent(ctx, s.Audit, actor, action, kind, id, changes)
}
