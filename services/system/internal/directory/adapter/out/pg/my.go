package pg

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// MyParticipations は人が所属か担当教員の参加を、今の年度が先・年度の番号の新しい順・名前順に返す。
// 所属は参加ごとに、もう一度引いて畳む（一参加一行）。
func (s *Store) MyParticipations(ctx context.Context, personID uuid.UUID) ([]app.MyParticipation, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.name, p.kind, p.status, p.organization_id, o.name, p.fiscal_year_id, fy.name, fy.is_current, fy.number,
  EXISTS (SELECT 1 FROM participation_advisor a WHERE a.participation_id = p.id AND a.person_id = $1) AS advisor
FROM participation p
JOIN organization o ON o.id = p.organization_id
JOIN fiscal_year fy ON fy.id = p.fiscal_year_id
WHERE EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p.id AND m.person_id = $1)
   OR EXISTS (SELECT 1 FROM participation_advisor a WHERE a.participation_id = p.id AND a.person_id = $1)
ORDER BY fy.is_current DESC, fy.number DESC, p.name, p.id`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MyParticipation{}
	index := map[uuid.UUID]int{}
	for rows.Next() {
		var p app.MyParticipation
		var kind, status string
		if err := rows.Scan(&p.ID, &p.Name, &kind, &status, &p.OrganizationID, &p.OrganizationName, &p.FiscalYearID, &p.FiscalYearName,
			&p.IsCurrent, &p.FiscalYearNumber, &p.Advisor); err != nil {
			return nil, err
		}
		p.Kind, p.Status = domain.Kind(kind), domain.Status(status)
		p.Memberships = []app.MyMembership{}
		index[p.ID] = len(out)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	ms, err := s.q(ctx).Query(ctx, `SELECT m.id, m.participation_id, m.role FROM membership m WHERE m.person_id = $1 ORDER BY m.id`, personID)
	if err != nil {
		return nil, err
	}
	defer ms.Close()
	for ms.Next() {
		var id, pid uuid.UUID
		var role string
		if err := ms.Scan(&id, &pid, &role); err != nil {
			return nil, err
		}
		if i, ok := index[pid]; ok {
			out[i].Memberships = append(out[i].Memberships, app.MyMembership{ID: id, Role: domain.Role(role)})
		}
	}
	return out, ms.Err()
}

// ParticipationMembers は参加の構成員（氏名・メール・役割）を名前の順に返す。
func (s *Store) ParticipationMembers(ctx context.Context, participationID uuid.UUID) ([]app.ParticipationMember, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.id, pe.id, pe.display_name, pe.email, m.role
FROM membership m JOIN person pe ON pe.id = m.person_id
WHERE m.participation_id = $1
ORDER BY pe.display_name, pe.id, m.id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ParticipationMember{}
	for rows.Next() {
		var r app.ParticipationMember
		var role string
		if err := rows.Scan(&r.MembershipID, &r.PersonID, &r.DisplayName, &r.Email, &role); err != nil {
			return nil, err
		}
		r.Role = domain.Role(role)
		out = append(out, r)
	}
	return out, rows.Err()
}
