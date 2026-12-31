package pg

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/app"
)

// AdvisorPeople は参加の担当教員を名前の順に返す。
func (s *Store) AdvisorPeople(ctx context.Context, participationID uuid.UUID) ([]app.AdvisorPerson, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT pe.id, pe.display_name, pe.email
FROM participation_advisor a JOIN person pe ON pe.id = a.person_id
WHERE a.participation_id = $1
ORDER BY pe.display_name, pe.id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.AdvisorPerson{}
	for rows.Next() {
		var r app.AdvisorPerson
		if err := rows.Scan(&r.PersonID, &r.DisplayName, &r.Email); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
