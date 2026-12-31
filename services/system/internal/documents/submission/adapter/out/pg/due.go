package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// dueJoin は、参加に効いている締切の延長（x）を付ける。元の締切より後のときだけ効く（11-FR-87）。
// 提出 s と要件 r を先に結んでおく。督促（notify の reminder_store）も同じ条件で読む。
const dueJoin = `LEFT JOIN requirement_due_extension x ON x.requirement_id = r.id AND x.participation_id = s.participation_id AND x.due_at > r.due_at`

// ExtendedDue は参加に効いている延長の締切を返す。なければ nil。
func (s *Store) ExtendedDue(ctx context.Context, requirementID, participationID uuid.UUID) (*time.Time, error) {
	var at time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT x.due_at FROM requirement_due_extension x JOIN requirement r ON r.id = x.requirement_id
WHERE x.requirement_id = $1 AND x.participation_id = $2 AND x.due_at > r.due_at`, requirementID, participationID).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &at, nil
}

// DueExtensions は要件の延長を、団体名の順に返す。
func (s *Store) DueExtensions(ctx context.Context, requirementID uuid.UUID) ([]app.DueExtension, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT x.requirement_id, x.participation_id, o.name, p.name, x.due_at, x.reason, x.granted_by, g.display_name, x.updated_at
FROM requirement_due_extension x
JOIN participation p ON p.id = x.participation_id
JOIN organization o ON o.id = p.organization_id
JOIN person g ON g.id = x.granted_by
WHERE x.requirement_id = $1 ORDER BY o.name, p.name, p.id`, requirementID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.DueExtension, error) {
		var e app.DueExtension
		err := row.Scan(&e.RequirementID, &e.ParticipationID, &e.OrganizationName, &e.ParticipationName, &e.DueAt, &e.Reason, &e.GrantedBy, &e.GrantedByName, &e.UpdatedAt)
		return e, err
	})
}

// RequirementParticipations は要件の提出がある参加（却下を除く）を返す。
func (s *Store) RequirementParticipations(ctx context.Context, requirementID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT sb.participation_id FROM submission sb
JOIN participation p ON p.id = sb.participation_id AND p.status <> 'rejected' WHERE sb.requirement_id = $1`, requirementID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// PutDueExtension は延長を書く。あれば置き換える。
func (s *Store) PutDueExtension(ctx context.Context, e app.DueExtension) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO requirement_due_extension (requirement_id, participation_id, due_at, reason, granted_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (requirement_id, participation_id) DO UPDATE SET due_at = EXCLUDED.due_at, reason = EXCLUDED.reason,
  granted_by = EXCLUDED.granted_by, updated_at = EXCLUDED.updated_at`,
		e.RequirementID, e.ParticipationID, e.DueAt, e.Reason, e.GrantedBy, e.UpdatedAt)
	return err
}

// DeleteDueExtension は延長を消す。なければ false。
func (s *Store) DeleteDueExtension(ctx context.Context, requirementID, participationID uuid.UUID) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM requirement_due_extension WHERE requirement_id = $1 AND participation_id = $2`, requirementID, participationID)
	return tag.RowsAffected() == 1, err
}
