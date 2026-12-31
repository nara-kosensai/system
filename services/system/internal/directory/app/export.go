package app

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// PersonRow は人の一行（年度の学年・学級・学科つき。年度の値がなければ nil）。10-FR-62・71
type PersonRow struct {
	ID          uuid.UUID
	DisplayName string
	Kana        string
	Email       string
	Affiliation string
	StudentNo   string
	Grade       *int
	ClassName   *string
	Department  *string
}

// StaffRow はスタッフの所属の一行（10-FR-62）
type StaffRow struct {
	PersonID    uuid.UUID
	DisplayName string
	Department  string
	Position    string
}

// ParticipationRow は年度の参加の一行（10-FR-62）
type ParticipationRow struct {
	OrganizationName string
	OrganizationKind string
	ID               uuid.UUID
	Kind             domain.Kind
	Name             string
	Status           string
	Location         string
	OwnerDepartment  string
	CustomerCode     string
}

// MembershipRow は年度の所属の一行。取込の見出しの前に団体の名前をつける（10-FR-62）
type MembershipRow struct {
	OrganizationName  string
	ParticipationName string
	Kind              domain.Kind
	DisplayName       string
	Email             string
	Role              domain.Role
}

// PeopleFilter は団体ごとの人の一覧のフィルター（10-FR-71）。nil のものは絞らない
type PeopleFilter struct {
	Kind           *domain.Kind
	OrganizationID *uuid.UUID
	Role           *domain.Role
}

// PeopleMembershipRow は年度の所属の一行（人と団体と参加。団体ごとの一覧の材料）
type PeopleMembershipRow struct {
	Person           PersonRow
	OrganizationID   uuid.UUID
	OrganizationName string
	OrganizationKind string
	ParticipationID  uuid.UUID
	Kind             domain.Kind
	Role             domain.Role
}

// ExportStore は書き出し（CSV と団体ごとの人の一覧）の永続化（adapter/out/pg が実装）。
type ExportStore interface {
	// ExportPeople は年度に所属かスタッフのある人。all なら全員。
	ExportPeople(ctx context.Context, yearID uuid.UUID, all bool) ([]PersonRow, error)
	ExportStaff(ctx context.Context, yearID uuid.UUID) ([]StaffRow, error)
	ExportParticipations(ctx context.Context, yearID uuid.UUID) ([]ParticipationRow, error)
	ExportMemberships(ctx context.Context, yearID uuid.UUID) ([]MembershipRow, error)
	// YearMemberships は年度の所属のうち、フィルターに合うもの
	YearMemberships(ctx context.Context, yearID uuid.UUID, f PeopleFilter) ([]PeopleMembershipRow, error)
	// UnaffiliatedStudents は年度に所属のない学生
	UnaffiliatedStudents(ctx context.Context, yearID uuid.UUID) ([]PersonRow, error)
}

// PeopleGroup は団体ごとの人の一組。団体が nil なら所属のない学生の一組（10-FR-71）
type PeopleGroup struct {
	Organization *PeopleGroupOrg
	Members      []PeopleGroupMember
}

// PeopleGroupOrg は一組の団体
type PeopleGroupOrg struct {
	ID   uuid.UUID
	Name string
	Kind string
}

// PeopleGroupMember は一組の中の人と、その団体での参加と役割
type PeopleGroupMember struct {
	Person         PersonRow
	Participations []PeopleGroupParticipation
}

// PeopleGroupParticipation は人の参加と役割（団体の中）
type PeopleGroupParticipation struct {
	ParticipationID uuid.UUID
	Kind            domain.Kind
	Role            domain.Role
}

// GroupPeopleByOrganization は所属の行を団体ごとにまとめる（10-FR-71）。
// 団体は名前の順（同じ名前は ID の順）。人はかな（なければ氏名）の順。
func GroupPeopleByOrganization(rows []PeopleMembershipRow) []PeopleGroup {
	type key struct{ org, person uuid.UUID }
	var groups []*PeopleGroup
	byOrg := map[uuid.UUID]*PeopleGroup{}
	// 人の位置は添字で持つ（Members の追加でスライスが伸びても崩れないように）
	byMember := map[key]int{}
	for _, r := range rows {
		g := byOrg[r.OrganizationID]
		if g == nil {
			g = &PeopleGroup{Organization: &PeopleGroupOrg{ID: r.OrganizationID, Name: r.OrganizationName, Kind: r.OrganizationKind}}
			byOrg[r.OrganizationID] = g
			groups = append(groups, g)
		}
		k := key{r.OrganizationID, r.Person.ID}
		i, ok := byMember[k]
		if !ok {
			g.Members = append(g.Members, PeopleGroupMember{Person: r.Person, Participations: []PeopleGroupParticipation{}})
			i = len(g.Members) - 1
			byMember[k] = i
		}
		m := &g.Members[i]
		m.Participations = append(m.Participations, PeopleGroupParticipation{ParticipationID: r.ParticipationID, Kind: r.Kind, Role: r.Role})
	}
	out := make([]PeopleGroup, 0, len(groups))
	for _, g := range groups {
		sortMembers(g.Members)
		out = append(out, *g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Organization, out[j].Organization
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID.String() < b.ID.String()
	})
	return out
}

// UnaffiliatedGroup は所属のない学生の一組（団体は nil）。人はかなの順（10-FR-71）
func UnaffiliatedGroup(people []PersonRow) PeopleGroup {
	members := make([]PeopleGroupMember, 0, len(people))
	for _, p := range people {
		members = append(members, PeopleGroupMember{Person: p, Participations: []PeopleGroupParticipation{}})
	}
	sortMembers(members)
	return PeopleGroup{Organization: nil, Members: members}
}

func sortMembers(ms []PeopleGroupMember) {
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i].Person, ms[j].Person
		ka, kb := sortKey(a), sortKey(b)
		if ka != kb {
			return ka < kb
		}
		if a.DisplayName != b.DisplayName {
			return a.DisplayName < b.DisplayName
		}
		return a.ID.String() < b.ID.String()
	})
}

// sortKey は並べる値。かながあればかな、なければ氏名
func sortKey(p PersonRow) string {
	if p.Kana != "" {
		return strings.TrimSpace(p.Kana)
	}
	return p.DisplayName
}

// requireYear は年度があるかを見る（なければ domain.ErrNotFound）
func (s *Service) requireYear(ctx context.Context, yearID uuid.UUID) error {
	_, err := s.GetFiscalYear(ctx, yearID)
	return err
}

// ExportPeopleCSV は年度の人の CSV（管理者。10-FR-62）
func (s *Service) ExportPeopleCSV(ctx context.Context, yearID uuid.UUID, all bool) ([]byte, error) {
	if err := s.requireYear(ctx, yearID); err != nil {
		return nil, err
	}
	rows, err := s.Exports.ExportPeople(ctx, yearID, all)
	if err != nil {
		return nil, err
	}
	return PeopleCSV(rows)
}

// ExportStaffCSV は年度のスタッフの所属の CSV（管理者。10-FR-62）
func (s *Service) ExportStaffCSV(ctx context.Context, yearID uuid.UUID) ([]byte, error) {
	if err := s.requireYear(ctx, yearID); err != nil {
		return nil, err
	}
	rows, err := s.Exports.ExportStaff(ctx, yearID)
	if err != nil {
		return nil, err
	}
	return StaffCSV(rows)
}

// ExportParticipationsCSV は年度の参加の CSV（管理者。10-FR-62）
func (s *Service) ExportParticipationsCSV(ctx context.Context, yearID uuid.UUID) ([]byte, error) {
	if err := s.requireYear(ctx, yearID); err != nil {
		return nil, err
	}
	rows, err := s.Exports.ExportParticipations(ctx, yearID)
	if err != nil {
		return nil, err
	}
	return ParticipationsCSV(rows)
}

// ExportMembershipsCSV は年度の所属の CSV（管理者。10-FR-62）
func (s *Service) ExportMembershipsCSV(ctx context.Context, yearID uuid.UUID) ([]byte, error) {
	if err := s.requireYear(ctx, yearID); err != nil {
		return nil, err
	}
	rows, err := s.Exports.ExportMemberships(ctx, yearID)
	if err != nil {
		return nil, err
	}
	return MembershipsCSV(rows)
}

// PeopleByOrganization は年度の人を団体ごとに並べる（管理者。10-FR-71）。
// unaffiliated が true なら、フィルターを見ずに所属のない学生の一組だけを返す。
func (s *Service) PeopleByOrganization(ctx context.Context, yearID uuid.UUID, f PeopleFilter, unaffiliated bool) ([]PeopleGroup, error) {
	if err := s.requireYear(ctx, yearID); err != nil {
		return nil, err
	}
	if unaffiliated {
		people, err := s.Exports.UnaffiliatedStudents(ctx, yearID)
		if err != nil {
			return nil, err
		}
		return []PeopleGroup{UnaffiliatedGroup(people)}, nil
	}
	rows, err := s.Exports.YearMemberships(ctx, yearID, f)
	if err != nil {
		return nil, err
	}
	return GroupPeopleByOrganization(rows), nil
}
