package pg

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// CurrentFiscalYearID は今の年度の ID。なければ domain.ErrNotFound。
func (s *Store) CurrentFiscalYearID(ctx context.Context) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT id FROM fiscal_year WHERE is_current`).Scan(&id)
	return id, notFound(err)
}

// LockPersonParticipations は、人の自分の団体・参加の作成を直列にする（取引の終わりまで）。
func (s *Store) LockPersonParticipations(ctx context.Context, personID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('person-participations:' || $1::text, 0))`, personID)
	return err
}

// LockParticipation は参加の行を鍵で止める。なければ domain.ErrNotFound。
func (s *Store) LockParticipation(ctx context.Context, id uuid.UUID) error {
	var got uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT id FROM participation WHERE id = $1 FOR UPDATE`, id).Scan(&got)
	return notFound(err)
}

// HasPosShop は参加にレジの店があるか。pos_shop.participation_id には外部キーがない。
func (s *Store) HasPosShop(ctx context.Context, participationID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pos_shop WHERE participation_id = $1)`, participationID).Scan(&ok)
	return ok, err
}

// DeleteParticipation は参加を消す。なければ domain.ErrNotFound。
func (s *Store) DeleteParticipation(ctx context.Context, id uuid.UUID) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM participation WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// OrganizationHasParticipations は団体に、どの年度でも参加が残っているかを返す。
func (s *Store) OrganizationHasParticipations(ctx context.Context, orgID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM participation WHERE organization_id = $1)`, orgID).Scan(&ok)
	return ok, err
}

// DeleteOrganization は団体を消す。なければ domain.ErrNotFound。
func (s *Store) DeleteOrganization(ctx context.Context, id uuid.UUID) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM organization WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
