// Package pg は Buddycom の写しの PostgreSQL の実装（Kosensai ID の DB）。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/buddycom/app"
	"github.com/fumikun/hr/services/accounts/internal/buddycom/domain"
)

// Store は buddycom_entitlement・buddycom_tenant・buddycom_login を読み書きする。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// AccountExists は人が Kosensai ID にいるか。
func (s *Store) AccountExists(ctx context.Context, person uuid.UUID) (bool, error) {
	var one int
	err := s.q(ctx).QueryRow(ctx, `SELECT 1 FROM account WHERE id = $1`, person).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ReplaceFor は人の割り当てを置き換える。KOS の割り当ての id は、KOS が決めた一意の値（別の人の行は同じ id で上書きする）。
func (s *Store) ReplaceFor(ctx context.Context, person uuid.UUID, items []domain.Entitlement, now time.Time) error {
	return s.R.Run(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		ids := make([]string, 0, len(items))
		for _, e := range items {
			ids = append(ids, e.ID)
		}
		// 今の人の行のうち、送られてこなかったものを消す
		if _, err := q.Exec(ctx, `DELETE FROM buddycom_entitlement WHERE person_id = $1 AND NOT (id = ANY($2::uuid[]))`,
			person, ids); err != nil {
			return err
		}
		for _, e := range items {
			// 同じ id は、同じ人の行だけを更新する。ほかの人の行と同じ id は拒む（割り当てを別の人へ移さない）
			tag, err := q.Exec(ctx, `INSERT INTO buddycom_entitlement (id, person_id, login_id, kind, display_name, department_name,
				valid_from, valid_until, approved, revoked, distribution_from, distribution_until, synced_at, title)
				VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, $10, $11, $12, $13, $14)
				ON CONFLICT (id) DO UPDATE SET login_id = EXCLUDED.login_id, kind = EXCLUDED.kind,
					display_name = EXCLUDED.display_name, department_name = EXCLUDED.department_name, title = EXCLUDED.title,
					valid_from = EXCLUDED.valid_from, valid_until = EXCLUDED.valid_until, approved = EXCLUDED.approved,
					revoked = EXCLUDED.revoked, distribution_from = EXCLUDED.distribution_from,
					distribution_until = EXCLUDED.distribution_until, synced_at = EXCLUDED.synced_at
				WHERE buddycom_entitlement.person_id = EXCLUDED.person_id`,
				e.ID, e.PersonID, e.LoginID, e.Kind, e.DisplayName, e.DepartmentName, e.ValidFrom, e.ValidUntil,
				e.Approved, e.Revoked, e.DistributionFrom, e.DistributionUntil, now, e.Title)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return domain.ErrIDConflict
			}
		}
		return nil
	})
}

// DeleteFor は人の割り当てを全部消す。
func (s *Store) DeleteFor(ctx context.Context, person uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM buddycom_entitlement WHERE person_id = $1`, person)
	return err
}

// ListFor は人の割り当ての写し。
func (s *Store) ListFor(ctx context.Context, person uuid.UUID) ([]domain.Entitlement, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, person_id, login_id, kind, display_name, COALESCE(department_name, ''),
		valid_from, valid_until, approved, revoked, distribution_from, distribution_until, title
		FROM buddycom_entitlement WHERE person_id = $1 ORDER BY valid_from, id`, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Entitlement
	for rows.Next() {
		var e domain.Entitlement
		if err := rows.Scan(&e.ID, &e.PersonID, &e.LoginID, &e.Kind, &e.DisplayName, &e.DepartmentName,
			&e.ValidFrom, &e.ValidUntil, &e.Approved, &e.Revoked, &e.DistributionFrom, &e.DistributionUntil, &e.Title); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Tenant はテナントのドメイン（未設定なら空）。
func (s *Store) Tenant(ctx context.Context) (string, error) {
	var d string
	err := s.q(ctx).QueryRow(ctx, `SELECT domain FROM buddycom_tenant WHERE id = 1`).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return d, err
}

// SetTenant はテナントのドメインを置く（1行だけ）。
func (s *Store) SetTenant(ctx context.Context, domainName string) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO buddycom_tenant (id, domain) VALUES (1, $1)
		ON CONFLICT (id) DO UPDATE SET domain = EXCLUDED.domain`, domainName)
	return err
}

// RecordLogin はログインの記録を書く（発行・拒否）。
func (s *Store) RecordLogin(ctx context.Context, in app.LoginRecord) error {
	id := in.ID
	if id == uuid.Nil {
		id = uuid.Must(uuid.NewV7())
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO buddycom_login (id, identity_id, person_id, result, reason, session_id, at)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7)`,
		id, in.EntitlementID, in.PersonID, in.Result, in.Reason, in.SessionID, in.At)
	return err
}

// Logins は人のログインの記録（新しい順）。
func (s *Store) Logins(ctx context.Context, person uuid.UUID, limit int) ([]app.LoginRecord, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, identity_id, person_id, result, COALESCE(reason, ''), session_id, at
		FROM buddycom_login WHERE person_id = $1 ORDER BY at DESC LIMIT $2`, person, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.LoginRecord
	for rows.Next() {
		var r app.LoginRecord
		if err := rows.Scan(&r.ID, &r.EntitlementID, &r.PersonID, &r.Result, &r.Reason, &r.SessionID, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
