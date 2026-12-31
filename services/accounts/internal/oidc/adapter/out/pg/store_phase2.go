package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// InsertPushed は PAR の要求を保存する（request_uri のハッシュで引く。06-FR-03）。
func (s *Store) InsertPushed(ctx context.Context, hash []byte, clientID, params string, now, expires time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_pushed_request (request_uri_hash, client_id, params, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, hash, clientID, params, now, expires)
	return err
}

// TakePushed は request_uri を一度だけ使う（使ったら used_at を入れる。期限切れ・使用済みは ErrNotFound）。
func (s *Store) TakePushed(ctx context.Context, hash []byte, now time.Time) (app.PushedRow, error) {
	var row app.PushedRow
	err := s.q(ctx).QueryRow(ctx, `UPDATE oidc_pushed_request SET used_at = $2
		WHERE request_uri_hash = $1 AND used_at IS NULL AND expires_at > $2 RETURNING client_id, params`, hash, now).
		Scan(&row.ClientID, &row.Params)
	if err != nil {
		return app.PushedRow{}, notFound(err)
	}
	return row, nil
}

// RecordAssertionJTI は private_key_jwt の jti を覚える。新しければ true（同じ jti があれば false）。
func (s *Store) RecordAssertionJTI(ctx context.Context, clientID, jti string, expires time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_assertion_jti (client_id, jti, expires_at) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, clientID, jti, expires)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// UseSignupTicketJTI は登録チケットの jti を覚える（一度だけ使える）。新しければ true（使用済みなら false）。
func (s *Store) UseSignupTicketJTI(ctx context.Context, jti, invite, clientID string, expires, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO signup_ticket_use (jti, invite, client_id, used_at, expires_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING`, jti, invite, clientID, now, expires)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// PairwiseKey は仮名の sub の鍵（封じたもの）。
func (s *Store) PairwiseKey(ctx context.Context) ([]byte, error) {
	var sealed []byte
	if err := s.q(ctx).QueryRow(ctx, `SELECT sealed FROM oidc_pairwise_key WHERE id = 1`).Scan(&sealed); err != nil {
		return nil, notFound(err)
	}
	return sealed, nil
}

// InsertPairwiseKey は仮名の鍵を一度だけ入れる（既にあれば何もしない）。
func (s *Store) InsertPairwiseKey(ctx context.Context, sealed []byte, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_pairwise_key (id, sealed, created_at) VALUES (1, $1, $2)
		ON CONFLICT (id) DO NOTHING`, sealed, now)
	return err
}

// MarkAuthRequestConsent は、この要求で同意の画面に答えたことを記録する（prompt=consent のため）。
func (s *Store) MarkAuthRequestConsent(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE oidc_auth_request SET consent_at = $2 WHERE id = $1`, id, at)
	return err
}

// InsertRefresh はリフレッシュトークンの1行を作る（保存するのはハッシュ）。
func (s *Store) InsertRefresh(ctx context.Context, r app.RefreshRow, hash []byte) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_refresh_token (id, family_id, token_hash, client_id, person_id, session_id,
		auth_request_id, scopes, audience, issued_at, idle_expires_at, family_expires_at, dpop_jkt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, ''))`, r.ID, r.FamilyID, hash, r.ClientID, r.PersonID, r.SessionID,
		r.AuthRequestID, nonNil(r.Scopes), nonNil(r.Audience), r.IssuedAt, r.IdleExpiresAt, r.FamilyExpiresAt, r.DPoPJKT)
	return err
}

// RefreshByHash はハッシュでリフレッシュトークンを引く。
func (s *Store) RefreshByHash(ctx context.Context, hash []byte) (app.RefreshRow, error) {
	var r app.RefreshRow
	var jkt *string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, family_id, client_id, person_id, session_id, auth_request_id, scopes, audience,
		issued_at, idle_expires_at, family_expires_at, used_at, revoked_at, dpop_jkt
		FROM oidc_refresh_token WHERE token_hash = $1`, hash).Scan(&r.ID, &r.FamilyID, &r.ClientID, &r.PersonID, &r.SessionID,
		&r.AuthRequestID, &r.Scopes, &r.Audience, &r.IssuedAt, &r.IdleExpiresAt, &r.FamilyExpiresAt, &r.UsedAt, &r.RevokedAt, &jkt)
	if err != nil {
		return app.RefreshRow{}, notFound(err)
	}
	if jkt != nil {
		r.DPoPJKT = *jkt
	}
	return r, nil
}

// MarkRefreshUsed は、使っていないリフレッシュトークンに使用の印を付ける（同時の使用は一つだけ通る）。
func (s *Store) MarkRefreshUsed(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET used_at = $2 WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL`, id, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RevokeFamily は系列のリフレッシュトークンをすべて失効させる（再利用の検知）。
func (s *Store) RevokeFamily(ctx context.Context, familyID uuid.UUID, at time.Time) (int, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET revoked_at = $2 WHERE family_id = $1 AND revoked_at IS NULL`, familyID, at)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RevokeFamiliesForRequest は、認可コードから出した系列をすべて失効させる（コードの再利用。06-FR-06）。
func (s *Store) RevokeFamiliesForRequest(ctx context.Context, requestID uuid.UUID, at time.Time) (int, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET revoked_at = $2
		WHERE family_id IN (SELECT family_id FROM oidc_refresh_token WHERE auth_request_id = $1) AND revoked_at IS NULL`, requestID, at)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// Consent は、人のクライアントへの同意の1件。
func (s *Store) Consent(ctx context.Context, person uuid.UUID, clientID string) (app.ConsentRow, error) {
	var c app.ConsentRow
	err := s.q(ctx).QueryRow(ctx, `SELECT person_id, client_id, scopes, granted_at FROM oidc_consent
		WHERE person_id = $1 AND client_id = $2`, person, clientID).Scan(&c.PersonID, &c.ClientID, &c.Scopes, &c.GrantedAt)
	if err != nil {
		return app.ConsentRow{}, notFound(err)
	}
	return c, nil
}

// UpsertConsent は同意を保存する（同じ人とクライアントなら、スコープを入れ替える）。
func (s *Store) UpsertConsent(ctx context.Context, c app.ConsentRow) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_consent (person_id, client_id, scopes, granted_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (person_id, client_id) DO UPDATE SET scopes = EXCLUDED.scopes, granted_at = EXCLUDED.granted_at`,
		c.PersonID, c.ClientID, nonNil(c.Scopes), c.GrantedAt)
	return err
}

// Consents は人が連携しているアプリの一覧（名前の順）。
func (s *Store) Consents(ctx context.Context, person uuid.UUID) ([]app.ConsentRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT c.person_id, c.client_id, cl.name, COALESCE(cl.logo_url, ''), c.scopes, c.granted_at
		FROM oidc_consent c JOIN oidc_client cl ON cl.id = c.client_id WHERE c.person_id = $1 ORDER BY cl.name, c.client_id`, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.ConsentRow
	for rows.Next() {
		var c app.ConsentRow
		if err := rows.Scan(&c.PersonID, &c.ClientID, &c.Name, &c.LogoURL, &c.Scopes, &c.GrantedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteConsent は同意を消す。消したら true。
func (s *Store) DeleteConsent(ctx context.Context, person uuid.UUID, clientID string) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_consent WHERE person_id = $1 AND client_id = $2`, person, clientID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RevokeForPersonClient は、その人とクライアントのリフレッシュトークンとアクセストークンを失効させる（06-FR-31）。
func (s *Store) RevokeForPersonClient(ctx context.Context, person uuid.UUID, clientID string, at time.Time) (int, int, error) {
	r, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET revoked_at = $3
		WHERE person_id = $1 AND client_id = $2 AND revoked_at IS NULL`, person, clientID, at)
	if err != nil {
		return 0, 0, err
	}
	a, err := s.q(ctx).Exec(ctx, `UPDATE oidc_token SET revoked_at = $3
		WHERE person_id = $1 AND client_id = $2 AND revoked_at IS NULL`, person, clientID, at)
	if err != nil {
		return 0, 0, err
	}
	return int(r.RowsAffected()), int(a.RowsAffected()), nil
}
