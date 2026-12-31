// Package app は希望（シフト）のユースケース。旧 Hono の availability と scope の振る舞いを、そのまま写す（16-FR-20）。
// 本人かどうかの判定は呼び出し側（互換の口）が行い、ここでは Actor の旧 users.id で監査の種類を決める。
package app

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// Actor は操作している人。LegacyID は旧 users.id（本人の操作か、管理者の代理かを分ける）。
type Actor struct {
	LegacyID  int
	Person    uuid.UUID
	Session   uuid.UUID
	RequestID string
}

// Department は部門（旧 departments）。
type Department struct {
	ID          int
	Name        string
	ActivatedAt *time.Time
}

// Slot は調整の対象になる枠（旧 shift_slots）。
type Slot struct {
	ID           int
	DepartmentID int
	PostID       int
	StartsAt     time.Time
	EndsAt       time.Time
}

// Role は人の部門の所属（旧 user_roles）。
type Role struct {
	DepartmentID         int
	RequiresAvailability bool
}

// InputStatus は人ごとの希望の入力状況（管理者の一覧）。
type InputStatus struct {
	UserID      int
	Name        string
	Email       string
	Required    bool
	SubmittedAt *time.Time
	EntryCount  int
}

// Store は永続化の口。実装は adapter/out/pg（旧 Drizzle の表をそのまま読み書きする）。
type Store interface {
	Period(ctx context.Context) (domain.Period, error)
	SetPeriod(ctx context.Context, p domain.Period) error
	// EventDays は保存された日程。saved が false なら未設定（枠の日から決める）
	EventDays(ctx context.Context) (days []string, saved bool, err error)
	SetEventDays(ctx context.Context, days []string) error
	Scopes(ctx context.Context) ([]domain.ScopeSetting, error)
	// SetScope は全部空なら設定を消す（全体の設定に戻す）
	SetScope(ctx context.Context, s domain.ScopeSetting) error
	Departments(ctx context.Context) ([]Department, error)
	Posts(ctx context.Context) ([]domain.PostScope, error)
	Slots(ctx context.Context) ([]Slot, error)
	// Roles は人の所属。人がいなければ exists が false
	Roles(ctx context.Context, userID int) (roles []Role, exists bool, err error)
	// Availability は保存済みの希望と、最後に保存した日時
	Availability(ctx context.Context, userID int) (submittedAt *time.Time, entries []domain.Entry, err error)
	// ReplaceAvailability は全置換し、保存日時を更新する
	ReplaceAvailability(ctx context.Context, userID int, entries []domain.Entry, at time.Time) error
	InputStatus(ctx context.Context) ([]InputStatus, error)
}

// Service はユースケースをまとめる。
type Service struct {
	Store  Store
	Runner tx.Runner
	Audit  auditport.Recorder
	Clock  clock.Clock
	// Reminder は希望をまだ出していない人への知らせ（受信箱）
	Reminder Reminder
}

// Reminder は希望の提出を、人ごとの締切を添えて知らせる。届けられた人数を返す（人の記録がない旧ユーザーには届かない）。
type Reminder interface {
	RemindAvailability(ctx context.Context, closesAt map[int]*time.Time) (int, error)
}

// DepartmentView は画面の部門（希望を入れる部門だけ）。
type DepartmentView struct {
	ID       int
	Name     string
	Open     bool
	OpensAt  *time.Time
	ClosesAt *time.Time
	Days     []string
}

// SlotView は本人が入れる枠（部門ごと）。
type SlotView struct {
	DepartmentID int
	StartsAt     time.Time
	EndsAt       time.Time
}

// View は希望の画面に必要な情報。
type View struct {
	Period      domain.Period
	Open        bool
	Departments []DepartmentView
	Days        []string
	Slots       []SlotView
	SubmittedAt *time.Time
	Entries     []domain.Entry
}

// ResolvedView は部門・持ち場に実際に効く設定（引き継ぎを反映済み）。
type ResolvedView struct {
	ID           int
	DepartmentID *int // 持ち場のみ
	Resolved     domain.Resolved
}

// ScopesView は管理者の受付設定の一覧。
type ScopesView struct {
	EventDays      []string
	EventDaysSaved bool
	Global         domain.Period
	Scopes         []domain.ScopeSetting
	Departments    []ResolvedView
	Posts          []ResolvedView
}

// scopeContext は受付期間・対象日の判断に要る設定を読む。日程が未設定なら、作られた枠の日を使う。
func (s *Service) scopeContext(ctx context.Context) (domain.ScopeContext, bool, error) {
	return loadScopeContext(ctx, s.Store)
}

// loadScopeContext は受付期間・対象日の設定を読む（Service と割り当てで共用）。
func loadScopeContext(ctx context.Context, st Store) (domain.ScopeContext, bool, error) {
	global, err := st.Period(ctx)
	if err != nil {
		return domain.ScopeContext{}, false, err
	}
	days, saved, err := st.EventDays(ctx)
	if err != nil {
		return domain.ScopeContext{}, false, err
	}
	scopes, err := st.Scopes(ctx)
	if err != nil {
		return domain.ScopeContext{}, false, err
	}
	if !saved {
		slots, err := st.Slots(ctx)
		if err != nil {
			return domain.ScopeContext{}, false, err
		}
		seen := map[string]bool{}
		days = []string{}
		for _, sl := range slots {
			if d := domain.JSTDay(sl.StartsAt); !seen[d] {
				seen[d] = true
				days = append(days, d)
			}
		}
		sort.Strings(days)
	}
	return domain.ScopeContext{Global: global, EventDays: days, Scopes: scopes}, saved, nil
}

// neededFor は本人が希望を入れる部門（希望入力が必要な役職の部門）と、その受付の状況。
type windowsResult struct {
	ctx     domain.ScopeContext
	posts   []domain.PostScope
	needed  []int
	windows []domain.DepartmentWindow
}

func (s *Service) windowsFor(ctx context.Context, userID int) (windowsResult, error) {
	sc, _, err := s.scopeContext(ctx)
	if err != nil {
		return windowsResult{}, err
	}
	roles, _, err := s.Store.Roles(ctx, userID)
	if err != nil {
		return windowsResult{}, err
	}
	posts, err := s.Store.Posts(ctx)
	if err != nil {
		return windowsResult{}, err
	}
	var needed []int
	for _, r := range roles {
		if r.RequiresAvailability {
			needed = append(needed, r.DepartmentID)
		}
	}
	return windowsResult{
		ctx: sc, posts: posts, needed: needed,
		windows: domain.DepartmentWindows(sc, needed, posts, userID, s.Clock.Now()),
	}, nil
}

// MyView は本人の希望の画面（受付状況・入れる枠・保存済みの希望）。
func (s *Service) MyView(ctx context.Context, userID int) (*View, error) {
	return s.view(ctx, userID)
}

// UserView は任意の人の希望の画面（管理者）。人がいなければ ErrNotFound。
func (s *Service) UserView(ctx context.Context, userID int) (*View, error) {
	_, exists, err := s.Store.Roles(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, domain.ErrNotFound
	}
	return s.view(ctx, userID)
}

func (s *Service) view(ctx context.Context, userID int) (*View, error) {
	w, err := s.windowsFor(ctx, userID)
	if err != nil {
		return nil, err
	}
	submitted, mine, err := s.Store.Availability(ctx, userID)
	if err != nil {
		return nil, err
	}
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return nil, err
	}
	slots, err := s.Store.Slots(ctx)
	if err != nil {
		return nil, err
	}
	winOf := map[int]domain.DepartmentWindow{}
	for _, x := range w.windows {
		winOf[x.DepartmentID] = x
	}
	postByID := map[int]domain.PostScope{}
	for _, p := range w.posts {
		postByID[p.ID] = p
	}
	v := &View{
		Period:      domain.Headline(w.windows, s.Clock.Now()),
		Open:        false,
		Departments: []DepartmentView{},
		Days:        []string{},
		Slots:       []SlotView{},
		SubmittedAt: submitted,
		Entries:     mine,
	}
	var allDays []string
	for _, x := range w.windows {
		if x.Open {
			v.Open = true
		}
		allDays = append(allDays, x.Days...)
	}
	for _, d := range depts {
		if !contains(w.needed, d.ID) {
			continue
		}
		x := winOf[d.ID]
		v.Departments = append(v.Departments, DepartmentView{ID: d.ID, Name: d.Name, Open: x.Open, OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, Days: x.Days})
	}
	v.Days = uniqueSorted(allDays)
	// 本人が入れる持ち場の、調整対象日の枠だけを見せる。合同の持ち場の枠は、本人が希望を入れる部門の枠として見せる
	for _, sl := range slots {
		p, hasPost := postByID[sl.PostID]
		if hasPost && p.Restricted && !contains(p.MemberIDs, userID) {
			continue
		}
		if !domain.IsSlotTargeted(w.ctx, sl.DepartmentID, sl.PostID, sl.StartsAt) {
			continue
		}
		targets := []int{sl.DepartmentID}
		if hasPost {
			targets = append([]int{p.DepartmentID}, p.SharedDepartmentIDs...)
		}
		for _, d := range targets {
			if contains(w.needed, d) {
				v.Slots = append(v.Slots, SlotView{DepartmentID: d, StartsAt: sl.StartsAt, EndsAt: sl.EndsAt})
			}
		}
	}
	return v, nil
}

// SaveMyAvailability は本人の希望を保存する。受付中の部門の行だけ変えられる。
// 失敗は *domain.PeriodClosedError・*domain.EntryErrors・ErrNotFound のどれか。
func (s *Service) SaveMyAvailability(ctx context.Context, actor Actor, userID int, entries []domain.Entry) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		w, err := s.windowsFor(ctx, userID)
		if err != nil {
			return err
		}
		anyOpen := false
		openDept := map[int]bool{}
		for _, x := range w.windows {
			if x.Open {
				anyOpen = true
			}
			openDept[x.DepartmentID] = x.Open
		}
		if !anyOpen {
			return &domain.PeriodClosedError{Rows: []string{}}
		}
		_, before, err := s.Store.Availability(ctx, userID)
		if err != nil {
			return err
		}
		prev, next := rowsOf(before), rowsOf(entries)
		var closed []string
		for _, key := range unionKeys(prev, next) {
			pv, pok := prev.get(key)
			nv, nok := next.get(key)
			if pok == nok && pv == nv {
				continue
			}
			if key == "ng" {
				if !anyOpen {
					closed = append(closed, key)
				}
				continue
			}
			// 受付の終わった部門の行は変えられない（残すだけ、消すだけなら変えたことになる）
			if id, ok := deptOfKey(key); ok {
				if open, known := openDept[id]; known && !open {
					closed = append(closed, key)
				}
			}
		}
		if len(closed) > 0 {
			return &domain.PeriodClosedError{Rows: closed}
		}
		// 希望入力が不要な部門（受付設定の対象外）には、新たに書き込めない
		var errs []domain.EntryError
		for i, e := range entries {
			if e.Type == domain.NG {
				continue
			}
			id := -1
			if e.DepartmentID != nil {
				id = *e.DepartmentID
			}
			_, isOpenDept := openDept[id]
			pk, pok := prev.get(deptKey(e.DepartmentID))
			nk, nok := next.get(deptKey(e.DepartmentID))
			if !isOpenDept && (pok != nok || pk != nk) {
				errs = append(errs, domain.EntryError{Index: i, Reason: "department_not_open"})
			}
		}
		if len(errs) > 0 {
			return &domain.EntryErrors{Errors: errs}
		}
		return s.save(ctx, actor, userID, entries)
	})
}

// SaveUserAvailability は任意の人の希望を保存する（管理者。期間外でも編集できる）。
func (s *Service) SaveUserAvailability(ctx context.Context, actor Actor, userID int, entries []domain.Entry) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.save(ctx, actor, userID, entries)
	})
}

// save は担当の部門に限って検証し、全置換で保存して操作履歴に残す（件数のみ。個別の内容は残さない）。
func (s *Service) save(ctx context.Context, actor Actor, userID int, entries []domain.Entry) error {
	roles, exists, err := s.Store.Roles(ctx, userID)
	if err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	allowed := make([]int, 0, len(roles))
	for _, r := range roles {
		allowed = append(allowed, r.DepartmentID)
	}
	if errs := domain.ValidateEntries(entries, allowed); len(errs) > 0 {
		return &domain.EntryErrors{Errors: errs}
	}
	now := s.Clock.Now()
	if err := s.Store.ReplaceAvailability(ctx, userID, entries, now); err != nil {
		return err
	}
	action := "availability.admin_edit"
	if actor.LegacyID == userID {
		action = "availability.save"
	}
	return s.record(ctx, actor, action, "availability", "user:"+strconv.Itoa(userID), map[string]any{"count": len(entries)})
}

// SetAvailabilityPeriod は全体の受付期間を設定する（管理者）。
func (s *Service) SetAvailabilityPeriod(ctx context.Context, actor Actor, p domain.Period) error {
	if p.OpensAt != nil && p.ClosesAt != nil && !p.ClosesAt.After(*p.OpensAt) {
		return domain.ErrInvalid
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.Store.Period(ctx)
		if err != nil {
			return err
		}
		if err := s.Store.SetPeriod(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, actor, "settings.availability_period", "settings", "availability_period",
			map[string]any{"before": periodMap(&before), "after": periodMap(&p)})
	})
}

// InputStatus は人ごとの希望の入力状況（管理者）。
func (s *Service) InputStatus(ctx context.Context) ([]InputStatus, error) {
	return s.Store.InputStatus(ctx)
}

// Remind は、希望をまだ出していない人のうち、いま入力できる人に知らせる（22-FR-54）。department が nil なら全部門。
// 受付の前と締切のあとは、知らせても入力できないので送らない。
func (s *Service) Remind(ctx context.Context, actor Actor, department *int) (int, error) {
	sent := 0
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		status, err := s.Store.InputStatus(ctx)
		if err != nil {
			return err
		}
		sc, _, err := s.scopeContext(ctx)
		if err != nil {
			return err
		}
		posts, err := s.Store.Posts(ctx)
		if err != nil {
			return err
		}
		now := s.Clock.Now()
		to := map[int]*time.Time{}
		for _, p := range status {
			if !p.Required || p.SubmittedAt != nil {
				continue
			}
			roles, _, err := s.Store.Roles(ctx, p.UserID)
			if err != nil {
				return err
			}
			var needed []int
			for _, r := range roles {
				if r.RequiresAvailability && (department == nil || r.DepartmentID == *department) {
					needed = append(needed, r.DepartmentID)
				}
			}
			windows := domain.DepartmentWindows(sc, needed, posts, p.UserID, now)
			for _, w := range windows {
				if w.Open {
					to[p.UserID] = domain.Headline(windows, now).ClosesAt
					break
				}
			}
		}
		if len(to) == 0 {
			return nil
		}
		if sent, err = s.Reminder.RemindAvailability(ctx, to); err != nil {
			return err
		}
		id := "all"
		if department != nil {
			id = "department:" + strconv.Itoa(*department)
		}
		return s.record(ctx, actor, "availability.remind", "availability", id, map[string]any{"count": sent})
	})
	return sent, err
}

// AvailabilityPeriod は全体の受付期間。
func (s *Service) AvailabilityPeriod(ctx context.Context) (domain.Period, error) {
	return s.Store.Period(ctx)
}

// Scopes は受付設定の一覧（引き継ぎを反映した、実際に使われる設定を含む）。
func (s *Service) Scopes(ctx context.Context) (*ScopesView, error) {
	sc, saved, err := s.scopeContext(ctx)
	if err != nil {
		return nil, err
	}
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return nil, err
	}
	posts, err := s.Store.Posts(ctx)
	if err != nil {
		return nil, err
	}
	out := &ScopesView{EventDays: sc.EventDays, EventDaysSaved: saved, Global: sc.Global, Scopes: sc.Scopes}
	for _, d := range depts {
		out.Departments = append(out.Departments, ResolvedView{ID: d.ID, Resolved: domain.ResolveScope(sc, d.ID, nil)})
	}
	for _, p := range posts {
		id := p.ID
		dept := p.DepartmentID
		out.Posts = append(out.Posts, ResolvedView{ID: p.ID, DepartmentID: &dept, Resolved: domain.ResolveScope(sc, p.DepartmentID, &id)})
	}
	return out, nil
}

// SetEventDays はイベントの日程を設定する（管理者）。日付は昇順に並べて保存する。
func (s *Service) SetEventDays(ctx context.Context, actor Actor, days []string) ([]string, error) {
	sorted := append([]string(nil), days...)
	sort.Strings(sorted)
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		before, saved, err := s.Store.EventDays(ctx)
		if err != nil {
			return err
		}
		if err := s.Store.SetEventDays(ctx, sorted); err != nil {
			return err
		}
		var b any
		if saved {
			b = map[string]any{"days": before}
		}
		return s.record(ctx, actor, "settings.event_days", "settings", "event_days",
			map[string]any{"before": b, "after": map[string]any{"days": sorted}})
	})
	return sorted, err
}

// SetScope は部門・持ち場の受付期間と対象日を設定する（管理者）。days が nil なら全体の日程に従う。
// 失敗は ErrNotFound（部門・持ち場がない）か ErrDayNotInEvent。
func (s *Service) SetScope(ctx context.Context, actor Actor, set domain.ScopeSetting) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		exists, err := s.scopeTargetExists(ctx, set.Type, set.ID)
		if err != nil {
			return err
		}
		if !exists {
			return domain.ErrNotFound
		}
		if set.Days != nil {
			sc, _, err := s.scopeContext(ctx)
			if err != nil {
				return err
			}
			for _, d := range set.Days {
				if !contains(sc.EventDays, d) {
					return domain.ErrDayNotInEvent
				}
			}
			set.Days = append([]string(nil), set.Days...)
			sort.Strings(set.Days)
		}
		all, err := s.Store.Scopes(ctx)
		if err != nil {
			return err
		}
		var before any
		for _, x := range all {
			if x.Type == set.Type && x.ID == set.ID {
				before = scopeMap(x)
			}
		}
		if err := s.Store.SetScope(ctx, set); err != nil {
			return err
		}
		var after any = scopeMap(set)
		if set.OpensAt == nil && set.ClosesAt == nil && set.Days == nil {
			after = nil
		}
		return s.record(ctx, actor, "settings.scope", "scope", string(set.Type)+":"+strconv.Itoa(set.ID),
			map[string]any{"before": before, "after": after})
	})
}

func (s *Service) scopeTargetExists(ctx context.Context, t domain.ScopeType, id int) (bool, error) {
	if t == domain.ScopeDepartment {
		depts, err := s.Store.Departments(ctx)
		if err != nil {
			return false, err
		}
		for _, d := range depts {
			if d.ID == id {
				return true, nil
			}
		}
		return false, nil
	}
	posts, err := s.Store.Posts(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range posts {
		if p.ID == id {
			return true, nil
		}
	}
	return false, nil
}

// record は操作履歴に残す。呼び出し元のトランザクションに入る。
func (s *Service) record(ctx context.Context, actor Actor, action, kind, id string, changes map[string]any) error {
	return recordEvent(ctx, s.Audit, actor, action, kind, id, changes)
}

// periodMap と scopeMap は操作履歴の変更内容（旧 audit_logs の before/after と同じ形のキー）
func periodMap(p *domain.Period) map[string]any {
	return map[string]any{"opensAt": p.OpensAt, "closesAt": p.ClosesAt}
}

func scopeMap(x domain.ScopeSetting) map[string]any {
	return map[string]any{"type": string(x.Type), "id": x.ID, "opensAt": x.OpensAt, "closesAt": x.ClosesAt, "days": x.Days}
}

// rowsOf は希望の行の内容（区分ごと、時刻の並べ替え済み）。比較用。
type rowMap struct {
	keys []string
	vals map[string]string
}

func rowsOf(entries []domain.Entry) rowMap {
	m := rowMap{vals: map[string]string{}}
	parts := map[string][]string{}
	for _, e := range entries {
		k := domain.RowKey(e)
		if _, seen := parts[k]; !seen {
			m.keys = append(m.keys, k)
		}
		parts[k] = append(parts[k], string(e.Type)+"|"+strconv.FormatInt(e.StartsAt.UnixMilli(), 10)+"|"+strconv.FormatInt(e.EndsAt.UnixMilli(), 10))
	}
	for k, v := range parts {
		sort.Strings(v)
		s := ""
		for i, x := range v {
			if i > 0 {
				s += ","
			}
			s += x
		}
		m.vals[k] = s
	}
	return m
}

func (m rowMap) get(k string) (string, bool) {
	v, ok := m.vals[k]
	return v, ok
}

// unionKeys は両方の区分の和（旧 Hono の Set と同じく、前の行の並びのあとに後の行の並び）。
func unionKeys(a, b rowMap) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range append(append([]string(nil), a.keys...), b.keys...) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func deptKey(id *int) string {
	if id == nil {
		return "dnull"
	}
	return "d" + strconv.Itoa(*id)
}

// deptOfKey は "d<id>" の区分から部門の id を返す。ng や dnull は false。
func deptOfKey(k string) (int, bool) {
	if len(k) < 2 || k[0] != 'd' {
		return 0, false
	}
	n, err := strconv.Atoi(k[1:])
	return n, err == nil
}

func contains[T comparable](xs []T, x T) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func uniqueSorted(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}
