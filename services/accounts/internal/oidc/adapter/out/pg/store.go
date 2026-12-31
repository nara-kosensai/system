// Package pg は OpenID Connect の Provider の永続化（PostgreSQL。SPEC-06 §6）。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// Store は app.Store の PostgreSQL の実装。
type Store struct{ r *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は PostgreSQL の店を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{r: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.r.Querier(ctx) }

// nonNil は nil の配列を空の配列にする（NULL は入れない。列は NOT NULL）。
func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// notFound は見つからないエラーを app の形にする。
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrNotFound
	}
	return err
}

// conflict は一意制約の違反を、競合のエラーにする。
func conflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return app.ErrConflict
	}
	return err
}

const clientCols = `id, name, COALESCE(logo_url, ''), kind, first_party, redirect_uris, post_logout_redirect_uris,
	COALESCE(backchannel_logout_uri, ''), allowed_scopes, subject_type, sector_id, auth_method, secret_hash IS NOT NULL,
	fedcm_origins, EXTRACT(EPOCH FROM access_token_ttl)::bigint, disabled_at, created_at, updated_at,
	jwks, require_par, allowed_resources, service`

func scanClient(row pgx.Row) (domain.Client, error) {
	var c domain.Client
	var ttlSec int64
	err := row.Scan(&c.ID, &c.Name, &c.LogoURL, &c.Kind, &c.FirstParty, &c.RedirectURIs, &c.PostLogoutRedirectURIs,
		&c.BackchannelLogoutURI, &c.AllowedScopes, &c.SubjectType, &c.SectorID, &c.AuthMethod, &c.HasSecret,
		&c.FedCMOrigins, &ttlSec, &c.DisabledAt, &c.CreatedAt, &c.UpdatedAt, &c.JWKS, &c.RequirePAR, &c.AllowedResources, &c.Service)
	if err != nil {
		return domain.Client{}, notFound(err)
	}
	c.AccessTokenTTL = time.Duration(ttlSec) * time.Second
	return c, nil
}

// Clients は登録の一覧（ID 順）。
func (s *Store) Clients(ctx context.Context) ([]domain.Client, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+clientCols+` FROM oidc_client ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Client
	for rows.Next() {
		c, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Client は登録の1件。
func (s *Store) Client(ctx context.Context, id string) (domain.Client, error) {
	return scanClient(s.q(ctx).QueryRow(ctx, `SELECT `+clientCols+` FROM oidc_client WHERE id = $1`, id))
}

// ClientSecretHash は機密クライアントの秘密のハッシュ（公開なら空）。
func (s *Store) ClientSecretHash(ctx context.Context, id string) (string, error) {
	var h *string
	if err := s.q(ctx).QueryRow(ctx, `SELECT secret_hash FROM oidc_client WHERE id = $1`, id).Scan(&h); err != nil {
		return "", notFound(err)
	}
	if h == nil {
		return "", nil
	}
	return *h, nil
}

// InsertClient は登録を作る（ID が重なれば ErrConflict）。
func (s *Store) InsertClient(ctx context.Context, c domain.Client, secretHash string) error {
	var hash *string
	if secretHash != "" {
		hash = &secretHash
	}
	var disabled *time.Time
	disabled = c.DisabledAt
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_client (id, name, logo_url, kind, first_party, redirect_uris,
	post_logout_redirect_uris, backchannel_logout_uri, allowed_scopes, subject_type, sector_id, auth_method, secret_hash,
	fedcm_origins, access_token_ttl, disabled_at, created_at, updated_at, jwks, require_par, allowed_resources, service)
	VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, NULLIF($8, ''), $9, $10, $11, $12, $13, $14, make_interval(secs => $15), $16, $17, $17, $18, $19, $20, $21)`,
		c.ID, c.Name, c.LogoURL, c.Kind, c.FirstParty, c.RedirectURIs, nonNil(c.PostLogoutRedirectURIs), c.BackchannelLogoutURI,
		c.AllowedScopes, c.SubjectType, c.SectorID, c.AuthMethod, hash, nonNil(c.FedCMOrigins), c.AccessTokenTTL.Seconds(), disabled, c.CreatedAt,
		jwksArg(c.JWKS), c.RequirePAR, nonNil(c.AllowedResources), c.Service)
	return conflict(err)
}

// UpdateClient は登録の内容を変える（秘密のハッシュと種類は変えない）。
func (s *Store) UpdateClient(ctx context.Context, c domain.Client) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_client SET name = $2, logo_url = NULLIF($3, ''), first_party = $4,
	redirect_uris = $5, post_logout_redirect_uris = $6, backchannel_logout_uri = NULLIF($7, ''), allowed_scopes = $8,
	sector_id = $9, fedcm_origins = $10, access_token_ttl = make_interval(secs => $11), disabled_at = $12, updated_at = $13,
	jwks = $14, allowed_resources = $15
	WHERE id = $1`, c.ID, c.Name, c.LogoURL, c.FirstParty, c.RedirectURIs, nonNil(c.PostLogoutRedirectURIs), c.BackchannelLogoutURI,
		c.AllowedScopes, c.SectorID, nonNil(c.FedCMOrigins), c.AccessTokenTTL.Seconds(), c.DisabledAt, c.UpdatedAt,
		jwksArg(c.JWKS), nonNil(c.AllowedResources))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrNotFound
	}
	return nil
}

// DeleteClient は登録を消す（そのクライアントの記録は一緒に消える）。
func (s *Store) DeleteClient(ctx context.Context, id string) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_client WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrNotFound
	}
	return nil
}

// LockKeys は鍵の表のロックを、トランザクションの終わりまで取る。
func (s *Store) LockKeys(ctx context.Context) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('oidc_signing_key'))`)
	return err
}

// Keys は署名鍵の一覧（作った順）。
func (s *Store) Keys(ctx context.Context) ([]app.KeyRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT kid, public_jwk, private_enc, state, created_at, activated_at, retired_at
		FROM oidc_signing_key ORDER BY created_at, kid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.KeyRow
	for rows.Next() {
		var k app.KeyRow
		var jwk []byte
		var st string
		if err := rows.Scan(&k.KID, &jwk, &k.PrivateEnc, &st, &k.CreatedAt, &k.ActivatedAt, &k.RetiredAt); err != nil {
			return nil, err
		}
		k.PublicJWK = jwk
		k.State = domain.KeyState(st)
		out = append(out, k)
	}
	return out, rows.Err()
}

// InsertKey は署名鍵を作る。
func (s *Store) InsertKey(ctx context.Context, k app.KeyRow) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_signing_key (kid, alg, public_jwk, private_enc, state, created_at, activated_at, retired_at)
		VALUES ($1, 'ES256', $2, $3, $4, $5, $6, $7)`, k.KID, json.RawMessage(k.PublicJWK), k.PrivateEnc, string(k.State), k.CreatedAt, k.ActivatedAt, k.RetiredAt)
	return conflict(err)
}

// SetKeyState は鍵の状態を変える（active なら activated_at、retired なら retired_at を入れる）。
func (s *Store) SetKeyState(ctx context.Context, kid string, state domain.KeyState, at time.Time) error {
	var tag pgconn.CommandTag
	var err error
	if state == domain.KeyActive {
		tag, err = s.q(ctx).Exec(ctx, `UPDATE oidc_signing_key SET state = 'active', activated_at = $2 WHERE kid = $1`, kid, at)
	} else {
		tag, err = s.q(ctx).Exec(ctx, `UPDATE oidc_signing_key SET state = $2, retired_at = $3 WHERE kid = $1`, kid, string(state), at)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrNotFound
	}
	return nil
}

// DeleteKey は鍵を消す（切り替えから30日たった旧い鍵）。
func (s *Store) DeleteKey(ctx context.Context, kid string) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_signing_key WHERE kid = $1`, kid)
	return err
}

// DeleteActiveKeys は現役の鍵を外す（緊急の更新。JWKS から即時に消える）。外した数を返す。
func (s *Store) DeleteActiveKeys(ctx context.Context) (int, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_signing_key WHERE state = 'active'`)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// InsertAuthRequest は認可要求を保留の行にする。
func (s *Store) InsertAuthRequest(ctx context.Context, r app.AuthRequestRow) error {
	params, err := json.Marshal(r.Params)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO oidc_auth_request (id, client_id, params, created_at, expires_at, signup_invite)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))`, r.ID, r.ClientID, params, r.CreatedAt, r.ExpiresAt, r.SignupInvite)
	return err
}

// AuthRequest は認可要求の1行。
func (s *Store) AuthRequest(ctx context.Context, id uuid.UUID) (app.AuthRequestRow, error) {
	var (
		r      app.AuthRequestRow
		params []byte
		person *uuid.UUID
		sess   *uuid.UUID
		acr    *string
	)
	err := s.q(ctx).QueryRow(ctx, `SELECT id, client_id, params, person_id, session_id, auth_time, acr, amr, answered_at, consent_at, created_at, expires_at,
		coalesce(signup_invite, '')
		FROM oidc_auth_request WHERE id = $1`, id).Scan(&r.ID, &r.ClientID, &params, &person, &sess, &r.AuthTime, &acr, &r.AMR,
		&r.AnsweredAt, &r.ConsentAt, &r.CreatedAt, &r.ExpiresAt, &r.SignupInvite)
	if err != nil {
		return app.AuthRequestRow{}, notFound(err)
	}
	if err := json.Unmarshal(params, &r.Params); err != nil {
		return app.AuthRequestRow{}, err
	}
	r.PersonID, r.SessionID = person, sess
	if acr != nil {
		r.ACR = *acr
	}
	return r, nil
}

// AnswerAuthRequest は答えを一度だけ書く（既に答えてあれば false）。
func (s *Store) AnswerAuthRequest(ctx context.Context, r app.AuthRequestRow, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_auth_request SET person_id = $2, session_id = $3, auth_time = $4, acr = $5,
		amr = $6, answered_at = $7, signup_invite = NULLIF($8, '') WHERE id = $1 AND answered_at IS NULL`, r.ID, r.PersonID, r.SessionID, r.AuthTime, r.ACR, r.AMR, at, r.SignupInvite)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// InsertCode は認可コードの記録（ハッシュだけ）。
func (s *Store) InsertCode(ctx context.Context, hash []byte, requestID uuid.UUID, issued, expires time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_code (code_hash, auth_request_id, issued_at, expires_at) VALUES ($1, $2, $3, $4)`,
		hash, requestID, issued, expires)
	return err
}

// UseCode は認可コードを一度だけ使う。2回目以降は Used、期限切れは Expired を返す（06-FR-06）。
func (s *Store) UseCode(ctx context.Context, hash []byte, now time.Time) (app.CodeUse, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `UPDATE oidc_code SET used_at = $2 WHERE code_hash = $1 AND used_at IS NULL AND expires_at > $2
		RETURNING auth_request_id`, hash, now).Scan(&id)
	if err == nil {
		return app.CodeUse{RequestID: id, Found: true}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return app.CodeUse{}, err
	}
	var used *time.Time
	var expires time.Time
	err = s.q(ctx).QueryRow(ctx, `SELECT auth_request_id, used_at, expires_at FROM oidc_code WHERE code_hash = $1`, hash).Scan(&id, &used, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.CodeUse{}, nil
	}
	if err != nil {
		return app.CodeUse{}, err
	}
	return app.CodeUse{RequestID: id, Found: true, Used: used != nil, Expired: used == nil && !now.Before(expires)}, nil
}

// InsertToken はアクセストークンの記録を作る。
func (s *Store) InsertToken(ctx context.Context, t app.TokenRow) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_token (jti, auth_request_id, client_id, person_id, session_id, scopes, audience, issued_at, expires_at, cnf_jkt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''))`, t.JTI, t.AuthRequestID, t.ClientID, t.PersonID, t.SessionID, t.Scopes, t.Audience,
		t.IssuedAt, t.ExpiresAt, t.JKT)
	return err
}

// Token はアクセストークンの記録の1件。
func (s *Store) Token(ctx context.Context, jti uuid.UUID) (app.TokenRow, error) {
	var t app.TokenRow
	var jkt *string
	err := s.q(ctx).QueryRow(ctx, `SELECT jti, auth_request_id, client_id, person_id, session_id, scopes, audience, issued_at, expires_at, revoked_at, cnf_jkt
		FROM oidc_token WHERE jti = $1`, jti).Scan(&t.JTI, &t.AuthRequestID, &t.ClientID, &t.PersonID, &t.SessionID, &t.Scopes,
		&t.Audience, &t.IssuedAt, &t.ExpiresAt, &t.RevokedAt, &jkt)
	if jkt != nil {
		t.JKT = *jkt
	}
	if err != nil {
		return app.TokenRow{}, notFound(err)
	}
	return t, nil
}

// RevokeTokensForRequest は、認可要求から出したアクセストークンをすべて失効させる（06-FR-06）。
func (s *Store) RevokeTokensForRequest(ctx context.Context, requestID uuid.UUID, now time.Time) (int, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE oidc_token SET revoked_at = $2 WHERE auth_request_id = $1 AND revoked_at IS NULL`, requestID, now)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RevokeToken は1つのアクセストークンを失効させる（phase 3 の取り消しで使う）。
func (s *Store) RevokeToken(ctx context.Context, jti uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE oidc_token SET revoked_at = $2 WHERE jti = $1 AND revoked_at IS NULL`, jti, now)
	return err
}

// InsertReveal は作成時の秘密を、申請した管理者のために封じて置く（24時間。一度だけ渡す）。
func (s *Store) InsertReveal(ctx context.Context, dualID, requestedBy uuid.UUID, clientID string, sealed []byte, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_client_secret_reveal (dual_id, requested_by, client_id, sealed, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, dualID, requestedBy, clientID, sealed, now, now.Add(24*time.Hour))
	return err
}

// TakeReveal は申請した管理者が、期限内に一度だけ取り出す（取り出すと消える）。
func (s *Store) TakeReveal(ctx context.Context, dualID, requestedBy uuid.UUID, now time.Time) (string, []byte, error) {
	var clientID string
	var sealed []byte
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM oidc_client_secret_reveal WHERE dual_id = $1 AND requested_by = $2 AND expires_at > $3
		RETURNING client_id, sealed`, dualID, requestedBy, now).Scan(&clientID, &sealed)
	if err != nil {
		return "", nil, notFound(err)
	}
	return clientID, sealed, nil
}

// jwksArg は JWKS を jsonb の引数にする（空なら NULL）。
func jwksArg(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return json.RawMessage(raw)
}

// Cleanup は期限の切れた認可要求（コードも一緒に）・一度だけの秘密・古いトークンの記録を消す。
// PAR の要求・jti の記録・リフレッシュトークンは、期限のあと少し残す（調べるため）。
func (s *Store) Cleanup(ctx context.Context, now time.Time) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_pushed_request WHERE expires_at < $1::timestamptz - interval '1 day'`, now); err != nil {
		return err
	}
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_assertion_jti WHERE expires_at < $1`, now); err != nil {
		return err
	}
	// DPoP の jti は、証明の iat の窓（60秒と時計のずれ）の後は要らない。2分残す
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM dpop_jti WHERE seen_at < $1::timestamptz - interval '2 minutes'`, now); err != nil {
		return err
	}
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_refresh_token WHERE family_expires_at < $1::timestamptz - interval '1 day'`, now); err != nil {
		return err
	}
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_auth_request WHERE expires_at < $1::timestamptz - interval '1 hour'`, now); err != nil {
		return err
	}
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_client_secret_reveal WHERE expires_at < $1`, now); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM oidc_token WHERE expires_at < $1::timestamptz - interval '1 day'`, now)
	return err
}
