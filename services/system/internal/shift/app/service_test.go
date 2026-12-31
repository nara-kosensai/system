package app

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 旧 Hono の security.test.ts（希望入力: 受付対象外の部門）・availability の規則の写し

type memStore struct {
	period    domain.Period
	eventDays []string
	saved     bool
	scopes    []domain.ScopeSetting
	depts     []Department
	posts     []domain.PostScope
	slots     []Slot
	roles     map[int][]Role
	avail     map[int]struct {
		at      *time.Time
		entries []domain.Entry
	}
	status []InputStatus
	writes int
}

func (m *memStore) Period(context.Context) (domain.Period, error) { return m.period, nil }
func (m *memStore) SetPeriod(_ context.Context, p domain.Period) error {
	m.period = p
	m.writes++
	return nil
}
func (m *memStore) EventDays(context.Context) ([]string, bool, error) {
	return m.eventDays, m.saved, nil
}
func (m *memStore) SetEventDays(_ context.Context, days []string) error {
	m.eventDays, m.saved = days, true
	m.writes++
	return nil
}
func (m *memStore) Scopes(context.Context) ([]domain.ScopeSetting, error) { return m.scopes, nil }
func (m *memStore) SetScope(_ context.Context, s domain.ScopeSetting) error {
	m.writes++
	out := m.scopes[:0:0]
	for _, x := range m.scopes {
		if !(x.Type == s.Type && x.ID == s.ID) {
			out = append(out, x)
		}
	}
	if s.OpensAt != nil || s.ClosesAt != nil || s.Days != nil {
		out = append(out, s)
	}
	m.scopes = out
	return nil
}
func (m *memStore) Departments(context.Context) ([]Department, error) { return m.depts, nil }
func (m *memStore) Posts(context.Context) ([]domain.PostScope, error) { return m.posts, nil }
func (m *memStore) Slots(context.Context) ([]Slot, error)             { return m.slots, nil }
func (m *memStore) Roles(_ context.Context, userID int) ([]Role, bool, error) {
	r, ok := m.roles[userID]
	return r, ok, nil
}
func (m *memStore) Availability(_ context.Context, userID int) (*time.Time, []domain.Entry, error) {
	a := m.avail[userID]
	return a.at, a.entries, nil
}
func (m *memStore) ReplaceAvailability(_ context.Context, userID int, entries []domain.Entry, at time.Time) error {
	m.writes++
	m.avail[userID] = struct {
		at      *time.Time
		entries []domain.Entry
	}{&at, entries}
	return nil
}
func (m *memStore) InputStatus(context.Context) ([]InputStatus, error) { return m.status, nil }

// noTx は Runner の代わり（テストは一つのトランザクションの中で読み書きするだけ）
type noTx struct{}

func (noTx) Run(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type memAudit struct{ events []auditport.Event }

func (a *memAudit) Record(_ context.Context, e auditport.Event) error {
	a.events = append(a.events, e)
	return nil
}

var (
	testNow = time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	tOpen   = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	tClose  = time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
)

type fixture struct {
	svc   *Service
	store *memStore
	audit *memAudit
}

// newFixture は部門1（受付中）と部門2（受付は締切済み）、利用者5（両方の部門に所属。部門1だけ希望が必要）、管理者1を作る
func newFixture(t *testing.T) fixture {
	t.Helper()
	open := domain.Period{OpensAt: &tOpen, ClosesAt: &tClose}
	st := &memStore{
		period:    open,
		eventDays: []string{"2026-11-07", "2026-11-08"},
		saved:     true,
		depts:     []Department{{ID: 1, Name: "総務部"}, {ID: 2, Name: "模擬店部"}},
		roles: map[int][]Role{
			5: {{DepartmentID: 1, RequiresAvailability: true}, {DepartmentID: 2, RequiresAvailability: false}},
			1: {{DepartmentID: 1, RequiresAvailability: true}},
			6: {{DepartmentID: 1, RequiresAvailability: true}, {DepartmentID: 2, RequiresAvailability: true}},
		},
		avail: map[int]struct {
			at      *time.Time
			entries []domain.Entry
		}{},
	}
	// 部門2は全体の期間から外して締切済みにする（個別設定で締切を過去に）
	past := testNow.Add(-time.Hour)
	st.scopes = []domain.ScopeSetting{{Type: domain.ScopeDepartment, ID: 2, OpensAt: &tOpen, ClosesAt: &past}}
	au := &memAudit{}
	svc := &Service{Store: st, Runner: noTx{}, Audit: au, Clock: clock.NewFake(testNow)}
	return fixture{svc: svc, store: st, audit: au}
}

func entry(typ domain.Type, dept *int, start, end string) domain.Entry {
	s, _ := time.Parse(time.RFC3339, start)
	e, _ := time.Parse(time.RFC3339, end)
	return domain.Entry{Type: typ, DepartmentID: dept, StartsAt: s, EndsAt: e}
}

func ip(i int) *int { return &i }

const (
	slot1 = "2026-11-07T09:00:00+09:00"
	slot2 = "2026-11-07T10:00:00+09:00"
)

func TestSaveMyAvailabilityRules(t *testing.T) {
	cases := []struct {
		name    string
		user    int
		entries []domain.Entry
		seed    []domain.Entry // 保存済みの希望
		setup   func(*fixture)
		wantErr func(error) bool
		wantN   int // 保存された行数（失敗のときは保存しない）
	}{
		{
			name: "受付期間外は、期間ごと閉じている（rows は空）",
			user: 5, entries: []domain.Entry{entry(domain.Want, ip(1), slot1, slot2)},
			setup: func(f *fixture) {
				past, later := testNow.Add(-time.Hour), testNow.Add(-time.Minute)
				f.store.period = domain.Period{OpensAt: &past, ClosesAt: &later}
				f.store.scopes = nil
			},
			wantErr: func(err error) bool {
				var c *domain.PeriodClosedError
				return errors.As(err, &c) && len(c.Rows) == 0
			},
		},
		{
			name: "受付中の部門に入れる → 保存",
			user: 5, entries: []domain.Entry{entry(domain.Want, ip(1), slot1, slot2), entry(domain.NG, nil, slot1, slot2)},
			wantN: 2,
		},
		{
			name: "希望が不要な部門（受付の締切済み）への入りたい・入れる → 422 department_not_open、何も保存しない",
			user: 5, entries: []domain.Entry{entry(domain.OK, ip(2), slot1, slot2)},
			wantErr: func(err error) bool {
				var e *domain.EntryErrors
				return errors.As(err, &e) && reflect.DeepEqual(e.Errors, []domain.EntryError{{Index: 0, Reason: "department_not_open"}})
			},
		},
		{
			name: "受付対象の行と対象外の行を一緒に送ると、全体を拒否",
			user: 5, entries: []domain.Entry{entry(domain.Want, ip(1), slot1, slot2), entry(domain.OK, ip(2), slot1, slot2)},
			wantErr: func(err error) bool {
				var e *domain.EntryErrors
				return errors.As(err, &e)
			},
		},
		{
			name:    "受付の終わった部門の既存の行を、時間を変えて書き換えるのは拒否（rows は部門の区分）",
			user:    6,
			seed:    []domain.Entry{entry(domain.OK, ip(2), slot1, slot2)},
			entries: []domain.Entry{entry(domain.OK, ip(2), slot1, "2026-11-01T11:00:00+09:00")},
			wantErr: func(err error) bool {
				var c *domain.PeriodClosedError
				return errors.As(err, &c) && reflect.DeepEqual(c.Rows, []string{"d2"})
			},
		},
		{
			name:    "受付の終わった部門の既存の行は、そのまま残せば他を編集できる",
			user:    5,
			seed:    []domain.Entry{entry(domain.OK, ip(2), slot1, slot2)},
			entries: []domain.Entry{entry(domain.OK, ip(2), slot1, slot2), entry(domain.Want, ip(1), slot1, slot2)},
			wantN:   2,
		},
		{
			name: "担当でない部門の行は、受付と関係なく 422 department_not_assigned",
			user: 1, entries: []domain.Entry{entry(domain.OK, ip(2), slot1, slot2)},
			wantErr: func(err error) bool {
				var e *domain.EntryErrors
				return errors.As(err, &e) && e.Errors[0].Reason == "department_not_open"
			},
		},
		{
			name: "人がいなければ、受付中の部門がないので period_closed",
			user: 99, entries: nil,
			wantErr: func(err error) bool {
				var c *domain.PeriodClosedError
				return errors.As(err, &c)
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.store.avail[c.user] = struct {
				at      *time.Time
				entries []domain.Entry
			}{nil, c.seed}
			if c.setup != nil {
				c.setup(&f)
			}
			err := f.svc.SaveMyAvailability(context.Background(), Actor{LegacyID: c.user}, c.user, c.entries)
			if c.wantErr != nil {
				if err == nil || !c.wantErr(err) {
					t.Fatalf("err = %v", err)
				}
				if f.store.writes != 0 {
					t.Errorf("失敗なのに %d 回書いた", f.store.writes)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got := len(f.store.avail[c.user].entries); got != c.wantN {
				t.Errorf("保存された行 = %d, want %d", got, c.wantN)
			}
		})
	}
}

func TestSaveAuditDistinguishesSelfAndAdmin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.svc.SaveMyAvailability(ctx, Actor{LegacyID: 5}, 5, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SaveUserAvailability(ctx, Actor{LegacyID: 1}, 5, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SaveUserAvailability(ctx, Actor{LegacyID: 1}, 1, nil); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range f.audit.events {
		actions = append(actions, e.Action)
	}
	want := []string{"availability.save", "availability.admin_edit", "availability.save"}
	if !reflect.DeepEqual(actions, want) {
		t.Errorf("actions = %v, want %v", actions, want)
	}
	if f.audit.events[0].Changes["count"] != 0 {
		t.Errorf("件数のみ残す: %v", f.audit.events[0].Changes)
	}
}

func TestAdminOverrideIgnoresPeriodAndOpenness(t *testing.T) {
	f := newFixture(t)
	f.store.period = domain.Period{} // 受付期間は未設定
	err := f.svc.SaveUserAvailability(context.Background(), Actor{LegacyID: 1}, 5,
		[]domain.Entry{entry(domain.OK, ip(2), slot1, slot2)})
	if err != nil {
		t.Fatalf("管理者は期間外・受付対象外でも担当部門なら編集できる: %v", err)
	}
}

func TestSaveUserAvailabilityNotFound(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.SaveUserAvailability(context.Background(), Actor{LegacyID: 1}, 99, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	if _, err := f.svc.UserView(context.Background(), 99); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("UserView err = %v", err)
	}
}

func TestMyViewShowsOnlyNeededDepartmentsAndOwnSlots(t *testing.T) {
	f := newFixture(t)
	f.store.posts = []domain.PostScope{
		{ID: 1, DepartmentID: 1},
		{ID: 2, DepartmentID: 1, Restricted: true, MemberIDs: []int{77}},
	}
	f.store.slots = []Slot{
		{ID: 1, DepartmentID: 1, PostID: 1, StartsAt: at(slot1), EndsAt: at(slot2)},
		{ID: 2, DepartmentID: 1, PostID: 2, StartsAt: at(slot2), EndsAt: at("2026-11-07T11:00:00+09:00")},
	}
	v, err := f.svc.MyView(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Departments) != 1 || v.Departments[0].ID != 1 || !v.Departments[0].Open {
		t.Errorf("departments = %+v（希望が必要な部門だけ、受付中なら open）", v.Departments)
	}
	if !v.Open {
		t.Errorf("open = false")
	}
	if len(v.Slots) != 1 || !v.Slots[0].StartsAt.Equal(at(slot1)) {
		t.Errorf("slots = %+v（限定の持ち場はメンバーでなければ出ない）", v.Slots)
	}
	if !reflect.DeepEqual(v.Days, []string{"2026-11-07", "2026-11-08"}) {
		t.Errorf("days = %v", v.Days)
	}
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestSetScopeRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := Actor{LegacyID: 1, Person: uuid.New()}
	cases := []struct {
		name string
		set  domain.ScopeSetting
		want error
	}{
		{"部門がなければ not found", domain.ScopeSetting{Type: domain.ScopeDepartment, ID: 9}, domain.ErrNotFound},
		{"持ち場がなければ not found", domain.ScopeSetting{Type: domain.ScopePost, ID: 9}, domain.ErrNotFound},
		{"日程にない日は、対象日にできない", domain.ScopeSetting{Type: domain.ScopeDepartment, ID: 1, Days: []string{"2026-12-01"}}, domain.ErrDayNotInEvent},
		{"日程の日なら保存", domain.ScopeSetting{Type: domain.ScopeDepartment, ID: 1, Days: []string{"2026-11-08"}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := f.svc.SetScope(ctx, admin, c.set)
			if !errors.Is(err, c.want) && !(c.want == nil && err == nil) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
	// 全部空にすると、設定を消す（全体の設定に戻す）
	if err := f.svc.SetScope(ctx, admin, domain.ScopeSetting{Type: domain.ScopeDepartment, ID: 1}); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.store.scopes {
		if s.Type == domain.ScopeDepartment && s.ID == 1 {
			t.Errorf("空の設定が残った: %+v", s)
		}
	}
}

func TestSetAvailabilityPeriodValidation(t *testing.T) {
	f := newFixture(t)
	later := tClose.Add(time.Hour)
	if err := f.svc.SetAvailabilityPeriod(context.Background(), Actor{}, domain.Period{OpensAt: &later, ClosesAt: &tOpen}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("締切が開始より前: %v", err)
	}
	// どちらか一方だけなら受け付ける（受付していない扱い）
	if err := f.svc.SetAvailabilityPeriod(context.Background(), Actor{}, domain.Period{OpensAt: &tOpen}); err != nil {
		t.Errorf("締切なし: %v", err)
	}
}

func TestSetEventDaysSorts(t *testing.T) {
	f := newFixture(t)
	got, err := f.svc.SetEventDays(context.Background(), Actor{}, []string{"2026-11-08", "2026-11-07"})
	if err != nil || !reflect.DeepEqual(got, []string{"2026-11-07", "2026-11-08"}) {
		t.Errorf("got %v, %v", got, err)
	}
}

type memReminder struct{ to map[int]*time.Time }

func (m *memReminder) RemindAvailability(_ context.Context, to map[int]*time.Time) (int, error) {
	m.to = to
	return len(to), nil
}

// 知らせるのは、希望が必要で、まだ出しておらず、いま入力できる人だけ（22-FR-54）
func TestRemindOnlyMissingAndOpen(t *testing.T) {
	f := newFixture(t)
	rem := &memReminder{}
	f.svc.Reminder = rem
	f.store.roles = map[int][]Role{
		1: {{DepartmentID: 1, RequiresAvailability: true}},
		5: {{DepartmentID: 1, RequiresAvailability: true}},
		6: {{DepartmentID: 1, RequiresAvailability: true}},
		7: {{DepartmentID: 2, RequiresAvailability: true}},
		8: {{DepartmentID: 1, RequiresAvailability: false}, {DepartmentID: 2, RequiresAvailability: true}},
	}
	f.store.status = []InputStatus{
		{UserID: 1, Required: false},
		{UserID: 5, Required: true},
		{UserID: 6, Required: true, SubmittedAt: &tOpen},
		{UserID: 7, Required: true},
		{UserID: 8, Required: true},
	}
	closed := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	f.store.scopes = []domain.ScopeSetting{{Type: domain.ScopeDepartment, ID: 2, OpensAt: &tOpen, ClosesAt: &closed}}

	n, err := f.svc.Remind(context.Background(), Actor{LegacyID: 1}, nil)
	if err != nil || n != 1 {
		t.Fatalf("Remind = %d, %v; want 1", n, err)
	}
	if c := rem.to[5]; c == nil || !c.Equal(tClose) {
		t.Errorf("to = %v, want user 5 with the closing time", rem.to)
	}
	if e := f.audit.events; len(e) != 1 || e[0].Action != "availability.remind" {
		t.Errorf("audit = %+v", e)
	}
	// ほかの部門だけを選ぶと、受付中の人がいないので送らず、記録もしない
	dept := 2
	rem.to = nil
	if n, err := f.svc.Remind(context.Background(), Actor{LegacyID: 1}, &dept); err != nil || n != 0 || rem.to != nil {
		t.Errorf("Remind(2) = %d, %v, to = %v; want nothing", n, err, rem.to)
	}
	if len(f.audit.events) != 1 {
		t.Errorf("audit after empty remind = %d, want 1", len(f.audit.events))
	}
}
