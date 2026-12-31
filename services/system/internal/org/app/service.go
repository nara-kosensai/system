// Package app は組織図（旧 Hono の org）のユースケース。16-FR-50 のとおり、表示の形は今のまま。
package app

import (
	"context"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/org/domain"
)

// Actor は操作している人（監査の記録に使う）。
type Actor struct {
	Person    uuid.UUID
	Session   uuid.UUID
	RequestID string
}

// Store は永続化の口。実装は adapter/out/pg（旧 Drizzle の表 users・user_roles・departments・department_units と settings）。
type Store interface {
	Departments(ctx context.Context) ([]domain.Department, error)
	Units(ctx context.Context) ([]domain.Unit, error)
	// Persons は全員（役職つき）。並びは ID 順
	Persons(ctx context.Context) ([]domain.Person, error)
	Leadership(ctx context.Context) (domain.Leadership, error)
	SetLeadership(ctx context.Context, l domain.Leadership) error
}

// Service は組織図のユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Audit  auditport.Recorder
}

// Chart は組織図（全員が見られる。メールアドレスは含めない）。
func (s *Service) Chart(ctx context.Context) (domain.Chart, error) {
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return domain.Chart{}, err
	}
	persons, err := s.Store.Persons(ctx)
	if err != nil {
		return domain.Chart{}, err
	}
	lead, err := s.Store.Leadership(ctx)
	if err != nil {
		return domain.Chart{}, err
	}
	units, err := s.Store.Units(ctx)
	if err != nil {
		return domain.Chart{}, err
	}
	// 名前の並びは旧 Hono と同じ日本語・数字の順。照合器は並行に使えないので、組み立てごとに作る
	col := collate.New(language.Japanese, collate.Numeric)
	less := func(a, b string) bool { return col.CompareString(a, b) < 0 }
	return domain.BuildChart(depts, persons, lead, units, less), nil
}

// RoleView は自分の所属の一行。
type RoleView struct {
	Department string
	Unit       *string
	Kind       string
	Position   *string
}

// Profile は自分の所属（部門・課班・役職）。人がいなければ空。
func (s *Service) Profile(ctx context.Context, userID int) ([]RoleView, error) {
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return nil, err
	}
	units, err := s.Store.Units(ctx)
	if err != nil {
		return nil, err
	}
	persons, err := s.Store.Persons(ctx)
	if err != nil {
		return nil, err
	}
	out := []RoleView{}
	for _, p := range persons {
		if p.ID != userID {
			continue
		}
		for _, r := range p.Roles {
			v := RoleView{Kind: r.Kind, Position: r.Position}
			for _, d := range depts {
				if d.ID == r.DepartmentID {
					v.Department = d.Name
				}
			}
			if r.UnitID != nil {
				for _, u := range units {
					if u.ID == *r.UnitID {
						name := u.Name
						v.Unit = &name
					}
				}
			}
			out = append(out, v)
		}
	}
	return out, nil
}

// LeadershipError は代表者・副代表者・直属の組み合わせが合わないこと（画面に出す code）。
type LeadershipError struct{ Code string }

func (e *LeadershipError) Error() string { return "org: " + e.Code }

// ErrInvalid は形（件数・範囲・文字数）が合わないこと。
var ErrInvalid = &LeadershipError{Code: "invalid"}

const (
	maxList  = 30
	maxTitle = 50
)

// SetLeadership は組織の代表者・副代表者・直属を保存する（管理者）。保存後の内容を返す。
// 副代表者と直属は代表者の下に置く。代表者がいなければ置けない。
func (s *Service) SetLeadership(ctx context.Context, actor Actor, in domain.Leadership) (domain.Leadership, error) {
	// 形の検査（件数・正の整数・役目の文字数）
	if len(in.DeputyIDs) > maxList || len(in.DirectReports) > maxList {
		return domain.Leadership{}, ErrInvalid
	}
	if in.RepresentativeID != nil && *in.RepresentativeID <= 0 {
		return domain.Leadership{}, ErrInvalid
	}
	for _, id := range in.DeputyIDs {
		if id <= 0 {
			return domain.Leadership{}, ErrInvalid
		}
	}
	var titled []domain.DirectReport
	for _, r := range in.DirectReports {
		if r.UserID <= 0 {
			return domain.Leadership{}, ErrInvalid
		}
		// 役目は前後の空白を落とし、空なら無し。50文字（UTF-16）まで
		var title *string
		if r.Title != nil {
			if t := strings.TrimSpace(*r.Title); t != "" {
				if jsLen(t) > maxTitle {
					return domain.Leadership{}, ErrInvalid
				}
				title = &t
			}
		}
		titled = append(titled, domain.DirectReport{UserID: r.UserID, Title: title})
	}
	// 同じ人が重なっていれば、最初のものだけ残す
	deputies := uniqueInts(in.DeputyIDs)
	var directs []domain.DirectReport
	for i, r := range titled {
		if firstDirect(titled, r.UserID) == i {
			directs = append(directs, r)
		}
	}
	directIDs := make([]int, 0, len(directs))
	for _, r := range directs {
		directIDs = append(directIDs, r.UserID)
	}
	rep := in.RepresentativeID
	// 副代表者・直属は、代表者の下に置く。代表者がいなければ置けない
	if rep == nil && len(deputies)+len(directIDs) > 0 {
		return domain.Leadership{}, &LeadershipError{Code: "representative_required"}
	}
	if rep != nil && contains(deputies, *rep) {
		return domain.Leadership{}, &LeadershipError{Code: "deputy_is_representative"}
	}
	if rep != nil && contains(directIDs, *rep) {
		return domain.Leadership{}, &LeadershipError{Code: "direct_report_is_representative"}
	}
	for _, id := range directIDs {
		if contains(deputies, id) {
			return domain.Leadership{}, &LeadershipError{Code: "direct_report_is_deputy"}
		}
	}
	persons, err := s.Store.Persons(ctx)
	if err != nil {
		return domain.Leadership{}, err
	}
	known := map[int]bool{}
	for _, p := range persons {
		known[p.ID] = true
	}
	ids := append(append([]int(nil), deputies...), directIDs...)
	if rep != nil {
		ids = append(ids, *rep)
	}
	for _, id := range ids {
		if !known[id] {
			return domain.Leadership{}, &LeadershipError{Code: "unknown_user"}
		}
	}
	l := domain.Leadership{RepresentativeID: rep, DeputyIDs: deputies, DirectReports: directs}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.Store.Leadership(ctx)
		if err != nil {
			return err
		}
		if err := s.Store.SetLeadership(ctx, l); err != nil {
			return err
		}
		return s.Audit.Record(ctx, auditport.Event{
			ActorPersonID:  actor.Person,
			ActorSessionID: actor.Session,
			Action:         "settings.org_leadership",
			ResourceKind:   "settings",
			ResourceID:     "org_representative",
			Result:         "success",
			RequestID:      actor.RequestID,
			Changes:        map[string]any{"before": leadershipMap(before), "after": leadershipMap(l)},
		})
	})
	return l, err
}

func leadershipMap(l domain.Leadership) map[string]any {
	var rep any
	if l.RepresentativeID != nil {
		rep = *l.RepresentativeID
	}
	dr := make([]map[string]any, 0, len(l.DirectReports))
	for _, r := range l.DirectReports {
		var t any
		if r.Title != nil {
			t = *r.Title
		}
		dr = append(dr, map[string]any{"userId": r.UserID, "title": t})
	}
	return map[string]any{"representativeId": rep, "deputyIds": l.DeputyIDs, "directReports": dr}
}

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		l := utf16.RuneLen(r)
		if l < 0 {
			l = 1
		}
		n += l
	}
	return n
}

func uniqueInts(xs []int) []int {
	out := []int{}
	for _, x := range xs {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func firstDirect(rs []domain.DirectReport, id int) int {
	for i, r := range rs {
		if r.UserID == id {
			return i
		}
	}
	return -1
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
