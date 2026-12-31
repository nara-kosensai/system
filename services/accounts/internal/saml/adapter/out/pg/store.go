// Package pg は SAML の IdP の永続化（saml_sp・saml_signing_key・saml_request_seen・saml_pending）。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/saml/app"
	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

const spCols = `id, name, entity_id, acs_url, name_id_format, sign_response, sign_assertion, COALESCE(sp_cert_pem, ''), disabled_at, created_at, updated_at`

func scanSP(row pgx.Row) (*app.SP, error) {
	var sp app.SP
	err := row.Scan(&sp.ID, &sp.Name, &sp.EntityID, &sp.ACSURL, &sp.NameIDFormat, &sp.SignResponse, &sp.SignAssertion,
		&sp.SPCertPEM, &sp.DisabledAt, &sp.CreatedAt, &sp.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sp, nil
}

// SPs は SP の全件（名前の順）。
func (s *Store) SPs(ctx context.Context) ([]app.SP, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+spCols+` FROM saml_sp ORDER BY name, entity_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.SP{}
	for rows.Next() {
		sp, err := scanSP(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sp)
	}
	return out, rows.Err()
}

// SP は1件。
func (s *Store) SP(ctx context.Context, id uuid.UUID) (*app.SP, error) {
	return scanSP(s.q(ctx).QueryRow(ctx, `SELECT `+spCols+` FROM saml_sp WHERE id = $1`, id))
}

// SPByEntityID は1件（無効化したものも返す）。
func (s *Store) SPByEntityID(ctx context.Context, entityID string) (*app.SP, error) {
	return scanSP(s.q(ctx).QueryRow(ctx, `SELECT `+spCols+` FROM saml_sp WHERE entity_id = $1`, entityID))
}

// InsertSP は SP を作る。
func (s *Store) InsertSP(ctx context.Context, sp app.SP) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_sp (id, name, entity_id, acs_url, name_id_format, sign_response, sign_assertion,
sp_cert_pem, disabled_at, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9, $10, $10)`,
		sp.ID, sp.Name, sp.EntityID, sp.ACSURL, sp.NameIDFormat, sp.SignResponse, sp.SignAssertion, sp.SPCertPEM, sp.DisabledAt, sp.CreatedAt)
	return err
}

// UpdateSP は SP の内容を上書きする。
func (s *Store) UpdateSP(ctx context.Context, sp app.SP) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE saml_sp SET name = $2, entity_id = $3, acs_url = $4, name_id_format = $5,
sign_response = $6, sign_assertion = $7, sp_cert_pem = NULLIF($8, ''), disabled_at = $9, updated_at = $10 WHERE id = $1`,
		sp.ID, sp.Name, sp.EntityID, sp.ACSURL, sp.NameIDFormat, sp.SignResponse, sp.SignAssertion, sp.SPCertPEM, sp.DisabledAt, sp.UpdatedAt)
	return err
}

// MarkSeen は AuthnRequest の ID を記録する（同じ ID が既にあれば false）。
func (s *Store) MarkSeen(ctx context.Context, spID uuid.UUID, requestID string, at time.Time) (bool, error) {
	ct, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_request_seen (sp_id, request_id, seen_at) VALUES ($1, $2, $3)
ON CONFLICT (sp_id, request_id) DO NOTHING`, spID, requestID, at)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

// MarkRequestAnswered は応答を返したことを一度だけ記録する（08-FR-09）。
func (s *Store) MarkRequestAnswered(ctx context.Context, spID uuid.UUID, requestID string, at time.Time) (bool, error) {
	ct, err := s.q(ctx).Exec(ctx, `UPDATE saml_request_seen SET answered_at = $3
WHERE sp_id = $1 AND request_id = $2 AND answered_at IS NULL`, spID, requestID, at)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

const keyCols = `id, private_key_enc, cert_pem, not_before, not_after, state, created_at`

func scanKey(row pgx.Row) (*app.SigningKey, error) {
	var k app.SigningKey
	err := row.Scan(&k.ID, &k.PrivateKeyEnc, &k.CertPEM, &k.NotBefore, &k.NotAfter, &k.State, &k.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// ActiveKey は現役の署名鍵（なければ nil）。
func (s *Store) ActiveKey(ctx context.Context) (*app.SigningKey, error) {
	return scanKey(s.q(ctx).QueryRow(ctx, `SELECT `+keyCols+` FROM saml_signing_key WHERE state = 'active'`))
}

// NextKeys は次の署名鍵。
func (s *Store) NextKeys(ctx context.Context) ([]app.SigningKey, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+keyCols+` FROM saml_signing_key WHERE state = 'next' ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.SigningKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

// CreateActiveKey は現役の鍵がなければ作る。同じ鍵を二つ作らないよう、トランザクションの中で助言ロックを取る。
func (s *Store) CreateActiveKey(ctx context.Context, k app.SigningKey) (*app.SigningKey, bool, error) {
	var active *app.SigningKey
	created := false
	err := s.R.Run(ctx, func(ctx context.Context) error {
		if _, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('saml_signing_key'))`); err != nil {
			return err
		}
		cur, err := s.ActiveKey(ctx)
		if err != nil {
			return err
		}
		if cur != nil {
			active = cur
			return nil
		}
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_signing_key (id, private_key_enc, cert_pem, not_before, not_after, state, created_at)
VALUES ($1, $2, $3, $4, $5, 'active', $6)`, k.ID, k.PrivateKeyEnc, k.CertPEM, k.NotBefore, k.NotAfter, k.CreatedAt); err != nil {
			return err
		}
		active, created = &k, true
		return nil
	})
	return active, created, err
}

const pendingCols = `id, sp_id, request_id, relay_state, acs_url, name_id, person_id, COALESCE(denied_reason, ''), answered_at, created_at, expires_at`

// InsertPending は保留の要求を作る。
func (s *Store) InsertPending(ctx context.Context, p app.Pending) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_pending (id, sp_id, request_id, relay_state, acs_url, name_id, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, p.ID, p.SPID, p.RequestID, p.RelayState, p.ACSURL, p.NameID, p.CreatedAt, p.ExpiresAt)
	return err
}

// Pending は1件（なければ nil）。
func (s *Store) Pending(ctx context.Context, id uuid.UUID) (*app.Pending, error) {
	var p app.Pending
	err := s.q(ctx).QueryRow(ctx, `SELECT `+pendingCols+` FROM saml_pending WHERE id = $1`, id).Scan(
		&p.ID, &p.SPID, &p.RequestID, &p.RelayState, &p.ACSURL, &p.NameID, &p.PersonID, &p.DeniedReason, &p.AnsweredAt, &p.CreatedAt, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// BindPending は最初に開いた本人を入れる（入っていなければ）。
func (s *Store) BindPending(ctx context.Context, id, personID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE saml_pending SET person_id = $2 WHERE id = $1 AND person_id IS NULL`, id, personID)
	return err
}

// MarkPendingDenied は拒否の理由を一度だけ入れる。
func (s *Store) MarkPendingDenied(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	ct, err := s.q(ctx).Exec(ctx, `UPDATE saml_pending SET denied_reason = $2 WHERE id = $1 AND denied_reason IS NULL`, id, reason)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

// MarkPendingAnswered は応答を返したことを入れる。
func (s *Store) MarkPendingAnswered(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE saml_pending SET answered_at = $2 WHERE id = $1`, id, at)
	return err
}

// Cleanup は期限の切れたものを消す（AuthnRequest の ID は10分、保留の要求は期限まで）。
func (s *Store) Cleanup(ctx context.Context, now time.Time) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM saml_request_seen WHERE seen_at < $1`, now.Add(-domain.ReplayWindow)); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM saml_pending WHERE expires_at < $1`, now)
	return err
}

// Keys は全部の鍵（作った順）。
func (s *Store) Keys(ctx context.Context) ([]app.SigningKey, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+keyCols+` FROM saml_signing_key ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.SigningKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

// InsertNextKey は準備中の鍵を作る。部分の一意の索引で、準備中の鍵は一つだけ。
func (s *Store) InsertNextKey(ctx context.Context, k app.SigningKey) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_signing_key (id, private_key_enc, cert_pem, not_before, not_after, state, created_at)
VALUES ($1, $2, $3, $4, $5, 'next', $6)`, k.ID, k.PrivateKeyEnc, k.CertPEM, k.NotBefore, k.NotAfter, k.CreatedAt)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return app.ErrConflict
	}
	return err
}

// DeleteNextKey は準備中の鍵を捨てる。
func (s *Store) DeleteNextKey(ctx context.Context) (bool, error) {
	ct, err := s.q(ctx).Exec(ctx, `DELETE FROM saml_signing_key WHERE state = 'next'`)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// ActivateNextKey は現役の鍵を retired にしてから、準備中の鍵を現役にする（現役は一つだけの索引の順）。
// 準備中の鍵がなければ false を返す（呼び出し側がトランザクションを戻す）。
func (s *Store) ActivateNextKey(ctx context.Context) (bool, error) {
	if _, err := s.q(ctx).Exec(ctx, `UPDATE saml_signing_key SET state = 'retired' WHERE state = 'active'`); err != nil {
		return false, err
	}
	ct, err := s.q(ctx).Exec(ctx, `UPDATE saml_signing_key SET state = 'active' WHERE state = 'next'`)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

// ClaimCertNotice は期限の通知を一度だけ記録する。
func (s *Store) ClaimCertNotice(ctx context.Context, keyID uuid.UUID, days int, at time.Time) (bool, error) {
	ct, err := s.q(ctx).Exec(ctx, `INSERT INTO saml_cert_notice (key_id, days, sent_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, keyID, days, at)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}
