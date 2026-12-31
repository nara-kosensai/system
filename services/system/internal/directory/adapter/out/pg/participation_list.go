package pg

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// Organizations は団体を名前順に返す。
func (s *Store) Organizations(ctx context.Context) ([]app.Organization, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, name, kind FROM organization ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Organization{}
	for rows.Next() {
		var o app.Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.Kind); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// YearParticipations は年度の参加を、種類・名前の順に返す。
func (s *Store) YearParticipations(ctx context.Context, yearID uuid.UUID) ([]app.ParticipationListItem, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.organization_id, o.name, p.kind, p.name, p.status, COALESCE(p.status_reason, ''),
  COALESCE(p.location, ''), p.owner_department_id, COALESCE(d.name, ''), COALESCE(p.customer_code, ''), p.version,
  (SELECT count(DISTINCT m.person_id) FROM membership m WHERE m.participation_id = p.id),
  (SELECT count(*) FROM participation_advisor a WHERE a.participation_id = p.id)
FROM participation p
JOIN organization o ON o.id = p.organization_id
LEFT JOIN department d ON d.id = p.owner_department_id
WHERE p.fiscal_year_id = $1
ORDER BY p.kind, p.name, p.id`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ParticipationListItem{}
	for rows.Next() {
		var p app.ParticipationListItem
		var kind, status string
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.OrganizationName, &kind, &p.Name, &status, &p.StatusReason,
			&p.Location, &p.OwnerDepartmentID, &p.OwnerDepartmentName, &p.CustomerCode, &p.Version,
			&p.MemberCount, &p.AdvisorCount); err != nil {
			return nil, err
		}
		p.FiscalYearID = yearID
		p.Kind, p.Status = domain.Kind(kind), domain.Status(status)
		out = append(out, p)
	}
	return out, rows.Err()
}
