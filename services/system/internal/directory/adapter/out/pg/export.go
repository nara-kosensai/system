package pg

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// personCols は人の列（年度の学年などを person_term から足す。$1 は年度）
const personCols = `p.id, p.display_name, COALESCE(p.kana, ''), p.email, p.affiliation, COALESCE(p.student_no, ''),
  pt.grade, pt.class_name, pt.department`

// personJoin は年度の person_term を結ぶ（$1 は年度）
const personJoin = `LEFT JOIN person_term pt ON pt.person_id = p.id AND pt.fiscal_year_id = $1`

// scanPerson は personCols の順に読む
func scanPerson(scan func(...any) error) (app.PersonRow, error) {
	var p app.PersonRow
	err := scan(&p.ID, &p.DisplayName, &p.Kana, &p.Email, &p.Affiliation, &p.StudentNo, &p.Grade, &p.ClassName, &p.Department)
	return p, err
}

// ExportPeople は年度に所属かスタッフのある人（all なら全員）。かなの順。
func (s *Store) ExportPeople(ctx context.Context, yearID uuid.UUID, all bool) ([]app.PersonRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+personCols+` FROM person p `+personJoin+`
WHERE $2::boolean
  OR EXISTS (SELECT 1 FROM membership m JOIN participation pa ON pa.id = m.participation_id
             WHERE m.person_id = p.id AND pa.fiscal_year_id = $1)
  OR EXISTS (SELECT 1 FROM staff_assignment sa WHERE sa.person_id = p.id AND sa.fiscal_year_id = $1)
ORDER BY COALESCE(p.kana, p.display_name), p.display_name, p.id`, yearID, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonRow
	for rows.Next() {
		p, err := scanPerson(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ExportStaff は年度のスタッフの所属（部門の名前つき）
func (s *Store) ExportStaff(ctx context.Context, yearID uuid.UUID) ([]app.StaffRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT sa.person_id, p.display_name, d.name, sa.position
FROM staff_assignment sa
JOIN person p ON p.id = sa.person_id
JOIN department d ON d.id = sa.department_id
WHERE sa.fiscal_year_id = $1
ORDER BY d.sort, d.name, p.display_name, sa.person_id`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.StaffRow
	for rows.Next() {
		var r app.StaffRow
		if err := rows.Scan(&r.PersonID, &r.DisplayName, &r.Department, &r.Position); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ExportParticipations は年度の参加（団体の名前と種類つき）
func (s *Store) ExportParticipations(ctx context.Context, yearID uuid.UUID) ([]app.ParticipationRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT o.name, o.kind, pa.id, pa.kind, pa.name, pa.status,
  COALESCE(pa.location, ''), COALESCE(d.name, ''), COALESCE(pa.customer_code, '')
FROM participation pa
JOIN organization o ON o.id = pa.organization_id
LEFT JOIN department d ON d.id = pa.owner_department_id
WHERE pa.fiscal_year_id = $1
ORDER BY o.name, o.id, pa.kind, pa.name, pa.id`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.ParticipationRow
	for rows.Next() {
		var r app.ParticipationRow
		var kind string
		if err := rows.Scan(&r.OrganizationName, &r.OrganizationKind, &r.ID, &kind, &r.Name, &r.Status,
			&r.Location, &r.OwnerDepartment, &r.CustomerCode); err != nil {
			return nil, err
		}
		r.Kind = domain.Kind(kind)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ExportMemberships は年度の所属（団体・参加・人の名前つき）
func (s *Store) ExportMemberships(ctx context.Context, yearID uuid.UUID) ([]app.MembershipRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT o.name, pa.name, pa.kind, pe.display_name, pe.email, m.role
FROM membership m
JOIN participation pa ON pa.id = m.participation_id
JOIN organization o ON o.id = pa.organization_id
JOIN person pe ON pe.id = m.person_id
WHERE pa.fiscal_year_id = $1
ORDER BY o.name, o.id, pa.name, pa.id, m.role, pe.display_name, pe.id`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.MembershipRow
	for rows.Next() {
		var r app.MembershipRow
		var kind, role string
		if err := rows.Scan(&r.OrganizationName, &r.ParticipationName, &kind, &r.DisplayName, &r.Email, &role); err != nil {
			return nil, err
		}
		r.Kind, r.Role = domain.Kind(kind), domain.Role(role)
		out = append(out, r)
	}
	return out, rows.Err()
}

// YearMemberships は年度の所属のうち、フィルターに合うもの（団体ごとの人の一覧の材料。10-FR-71）
func (s *Store) YearMemberships(ctx context.Context, yearID uuid.UUID, f app.PeopleFilter) ([]app.PeopleMembershipRow, error) {
	var kind, role *string
	if f.Kind != nil {
		k := string(*f.Kind)
		kind = &k
	}
	if f.Role != nil {
		r := string(*f.Role)
		role = &r
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT `+personCols+`, o.id, o.name, o.kind, pa.id, pa.kind, m.role
FROM membership m
JOIN participation pa ON pa.id = m.participation_id
JOIN organization o ON o.id = pa.organization_id
JOIN person p ON p.id = m.person_id
`+personJoin+`
WHERE pa.fiscal_year_id = $1
  AND ($2::text IS NULL OR pa.kind = $2)
  AND ($3::uuid IS NULL OR o.id = $3)
  AND ($4::text IS NULL OR m.role = $4)
ORDER BY o.name, o.id, pa.kind, pa.id`, yearID, kind, f.OrganizationID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PeopleMembershipRow
	for rows.Next() {
		var r app.PeopleMembershipRow
		var pk, mr string
		p, err := scanPerson(func(dst ...any) error {
			return rows.Scan(append(dst, &r.OrganizationID, &r.OrganizationName, &r.OrganizationKind, &r.ParticipationID, &pk, &mr)...)
		})
		if err != nil {
			return nil, err
		}
		r.Person = p
		r.Kind, r.Role = domain.Kind(pk), domain.Role(mr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// UnaffiliatedStudents は年度に所属のない学生（かなの順）。10-FR-71
func (s *Store) UnaffiliatedStudents(ctx context.Context, yearID uuid.UUID) ([]app.PersonRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+personCols+` FROM person p `+personJoin+`
WHERE p.affiliation = 'student'
  AND NOT EXISTS (SELECT 1 FROM membership m JOIN participation pa ON pa.id = m.participation_id
                  WHERE m.person_id = p.id AND pa.fiscal_year_id = $1)
ORDER BY COALESCE(p.kana, p.display_name), p.display_name, p.id`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonRow
	for rows.Next() {
		p, err := scanPerson(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
