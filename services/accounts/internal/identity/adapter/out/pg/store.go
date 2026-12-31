// Package pg は identity の永続化を PostgreSQL で行う。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func mustOne(n int64) error {
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const personCols = `id, email, display_name, status, is_admin, admin_since, webauthn_user_handle`

func scanPerson(row pgx.Row) (*domain.Person, error) {
	var p domain.Person
	var id uuid.UUID
	var st string
	if err := row.Scan(&id, &p.Email, &p.DisplayName, &st, &p.IsAdmin, &p.AdminSince, &p.WebAuthnHandle); err != nil {
		return nil, notFound(err)
	}
	p.ID, p.Status = id, domain.Status(st)
	return &p, nil
}

func (s *Store) PersonByID(ctx context.Context, id uuid.UUID) (*domain.Person, error) {
	return scanPerson(s.q(ctx).QueryRow(ctx, `SELECT `+personCols+` FROM account WHERE id = $1`, id))
}

func (s *Store) PersonByEmail(ctx context.Context, email string) (*domain.Person, error) {
	return scanPerson(s.q(ctx).QueryRow(ctx, `SELECT `+personCols+` FROM account WHERE email = lower($1)`, email))
}

func (s *Store) PersonByWebAuthnHandle(ctx context.Context, h []byte) (*domain.Person, error) {
	return scanPerson(s.q(ctx).QueryRow(ctx, `SELECT `+personCols+` FROM account WHERE webauthn_user_handle = $1`, h))
}

func (s *Store) SetWebAuthnHandle(ctx context.Context, id uuid.UUID, h []byte) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE account SET webauthn_user_handle = $2, updated_at = now() WHERE id = $1 AND webauthn_user_handle IS NULL`, id, h)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) SetStatus(ctx context.Context, id uuid.UUID, st domain.Status) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE account SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, string(st))
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

// Activated は、管理者か、アクティベートの日時が来ているか（Kosensai ID は部門・所属の有効化を持たない）
func (s *Store) Activated(ctx context.Context, p *domain.Person, now time.Time) (bool, error) {
	if p.IsAdmin {
		return true, nil
	}
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT activated_at IS NOT NULL AND activated_at <= $2 FROM account WHERE id = $1`, p.ID, now).Scan(&ok)
	return ok, notFound(err)
}

const passkeyCols = `id, person_id, credential_id, public_key, sign_count, transports, backup_eligible, backup_state, aaguid, coalesce(nickname, ''), flagged_at, last_used_at, created_at`

func scanPasskey(row pgx.Row) (*app.Passkey, error) {
	var k app.Passkey
	var sc int64
	var aaguid *uuid.UUID
	if err := row.Scan(&k.ID, &k.PersonID, &k.CredentialID, &k.PublicKey, &sc, &k.Transports, &k.BackupEligible, &k.BackupState, &aaguid, &k.Nickname, &k.FlaggedAt, &k.LastUsedAt, &k.CreatedAt); err != nil {
		return nil, notFound(err)
	}
	k.SignCount = uint32(sc) // #nosec G115 -- sign_count は uint32 の値からしか入らない
	if aaguid != nil {
		k.AAGUID = *aaguid
	}
	return &k, nil
}

func (s *Store) Passkeys(ctx context.Context, personID uuid.UUID) ([]app.Passkey, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+passkeyCols+` FROM passkey WHERE person_id = $1 ORDER BY created_at`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Passkey
	for rows.Next() {
		k, err := scanPasskey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

func (s *Store) PasskeyByCredentialID(ctx context.Context, credID []byte) (*app.Passkey, error) {
	return scanPasskey(s.q(ctx).QueryRow(ctx, `SELECT `+passkeyCols+` FROM passkey WHERE credential_id = $1`, credID))
}

func (s *Store) InsertPasskey(ctx context.Context, k *app.Passkey) error {
	var nick *string
	if k.Nickname != "" {
		nick = &k.Nickname
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO passkey (id, person_id, credential_id, public_key, sign_count, transports, backup_eligible, backup_state, aaguid, nickname, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)`,
		k.ID, k.PersonID, k.CredentialID, k.PublicKey, int64(k.SignCount), k.Transports, k.BackupEligible, k.BackupState, k.AAGUID, nick, k.CreatedAt)
	return err
}

func (s *Store) UsePasskey(ctx context.Context, id uuid.UUID, signCount uint32, backupState bool, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE passkey SET sign_count = $2, backup_state = $3, last_used_at = $4, updated_at = $4 WHERE id = $1`, id, int64(signCount), backupState, now)
	return err
}

func (s *Store) FlagPasskey(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE passkey SET flagged_at = $2, updated_at = $2 WHERE id = $1`, id, now)
	return err
}

func (s *Store) RenamePasskey(ctx context.Context, personID, id uuid.UUID, name string) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE passkey SET nickname = nullif($3, ''), updated_at = now() WHERE id = $2 AND person_id = $1`, personID, id, name)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) DeletePasskey(ctx context.Context, personID, id uuid.UUID) error {
	t, err := s.q(ctx).Exec(ctx, `DELETE FROM passkey WHERE id = $2 AND person_id = $1`, personID, id)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) CountCredentials(ctx context.Context, personID uuid.UUID) (int, error) {
	var n int
	// 人の行を FOR UPDATE で固定し、同時に2つを消して0になるのを防ぐ
	if _, err := s.q(ctx).Exec(ctx, `SELECT 1 FROM account WHERE id = $1 FOR UPDATE`, personID); err != nil {
		return 0, err
	}
	err := s.q(ctx).QueryRow(ctx, `SELECT (SELECT count(*) FROM passkey WHERE person_id = $1 AND flagged_at IS NULL)
  + (SELECT count(*) FROM federated_identity WHERE person_id = $1)`, personID).Scan(&n)
	return n, err
}

func (s *Store) FederatedBySubject(ctx context.Context, provider, tenant, subject string) (*app.Federated, error) {
	var f app.Federated
	err := s.q(ctx).QueryRow(ctx, `SELECT id, person_id, provider, tenant, subject, linked_at FROM federated_identity WHERE provider = $1 AND tenant = $2 AND subject = $3`,
		provider, tenant, subject).Scan(&f.ID, &f.PersonID, &f.Provider, &f.Tenant, &f.Subject, &f.LinkedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &f, nil
}

func (s *Store) FederatedOf(ctx context.Context, personID uuid.UUID, provider string) (*app.Federated, error) {
	var f app.Federated
	err := s.q(ctx).QueryRow(ctx, `SELECT id, person_id, provider, tenant, subject, linked_at FROM federated_identity WHERE person_id = $1 AND provider = $2 LIMIT 1`,
		personID, provider).Scan(&f.ID, &f.PersonID, &f.Provider, &f.Tenant, &f.Subject, &f.LinkedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &f, nil
}

func (s *Store) InsertFederated(ctx context.Context, f *app.Federated) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO federated_identity (id, person_id, provider, tenant, subject) VALUES ($1,$2,$3,$4,$5)`,
		f.ID, f.PersonID, f.Provider, f.Tenant, f.Subject)
	return err
}

func (s *Store) TouchFederated(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE federated_identity SET last_used_at = $2 WHERE id = $1`, id, now)
	return err
}

func amrStrings(fs []domain.Factor) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = string(f)
	}
	return out
}

func (s *Store) InsertSession(ctx context.Context, ss *domain.Session, h []byte, ip string) error {
	ft, err := json.Marshal(ss.FactorTimes)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO session (id, token_hash, person_id, amr, aal, auth_time, factor_times, device_label, ip_prefix, created_at, last_seen_at, expires_at, signup_invite)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::inet,$10,$11,$12,nullif($13, ''))`,
		uuid.UUID(ss.ID), h, uuid.UUID(ss.PersonID), amrStrings(ss.AMR), string(ss.AAL), ss.AuthTime, ft, ss.DeviceLabel, ipPrefix(ip), ss.CreatedAt, ss.LastSeenAt, ss.ExpiresAt, ss.SignupInvite)
	return err
}

const sessionCols = `s.id, s.person_id, s.amr, s.aal, s.auth_time, s.factor_times, coalesce(s.device_label, ''), s.created_at, s.last_seen_at, s.expires_at, s.revoked_at, coalesce(s.signup_invite, '')`

func scanSession(dst []any) (*domain.Session, []any) {
	ss := &domain.Session{}
	var id, pid uuid.UUID
	var amr []string
	var aal string
	var ft []byte
	cols := []any{&id, &pid, &amr, &aal, &ss.AuthTime, &ft, &ss.DeviceLabel, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt, &ss.RevokedAt, &ss.SignupInvite}
	return ss, append(cols, dst...)
}

func finishSession(ss *domain.Session, cols []any) error {
	ss.ID = *cols[0].(*uuid.UUID)
	ss.PersonID = *cols[1].(*uuid.UUID)
	for _, a := range *cols[2].(*[]string) {
		ss.AMR = append(ss.AMR, domain.Factor(a))
	}
	ss.AAL = domain.AAL(*cols[3].(*string))
	return json.Unmarshal(*cols[5].(*[]byte), &ss.FactorTimes)
}

func (s *Store) SessionByTokenHash(ctx context.Context, h []byte) (*app.SessionRow, error) {
	var p domain.Person
	var pidd uuid.UUID
	var st string
	ss, cols := scanSession([]any{&pidd, &p.Email, &p.DisplayName, &st, &p.IsAdmin, &p.AdminSince, &p.WebAuthnHandle})
	err := s.q(ctx).QueryRow(ctx, `SELECT `+sessionCols+`, p.id, p.email, p.display_name, p.status, p.is_admin, p.admin_since, p.webauthn_user_handle
FROM session s JOIN account p ON p.id = s.person_id WHERE s.token_hash = $1`, h).Scan(cols...)
	if err != nil {
		return nil, notFound(err)
	}
	if err := finishSession(ss, cols); err != nil {
		return nil, err
	}
	p.ID, p.Status = pidd, domain.Status(st)
	return &app.SessionRow{Session: ss, Person: &p}, nil
}

func (s *Store) SessionByID(ctx context.Context, id uuid.UUID) (*domain.Session, error) {
	ss, cols := scanSession(nil)
	if err := s.q(ctx).QueryRow(ctx, `SELECT `+sessionCols+` FROM session s WHERE s.id = $1 AND s.revoked_at IS NULL`, id).Scan(cols...); err != nil {
		return nil, notFound(err)
	}
	return ss, finishSession(ss, cols)
}

func (s *Store) TouchSession(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE session SET last_seen_at = $2 WHERE id = $1`, id, now)
	return err
}

func (s *Store) ReplaceSessionToken(ctx context.Context, ss *domain.Session, h []byte) error {
	ft, err := json.Marshal(ss.FactorTimes)
	if err != nil {
		return err
	}
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET token_hash = $2, amr = $3, aal = $4, factor_times = $5 WHERE id = $1 AND revoked_at IS NULL`,
		uuid.UUID(ss.ID), h, amrStrings(ss.AMR), string(ss.AAL), ft)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) RevokeSession(ctx context.Context, personID, id uuid.UUID, now time.Time) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $3 WHERE id = $2 AND person_id = $1 AND revoked_at IS NULL`, personID, id, now)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) RevokeAllSessions(ctx context.Context, personID uuid.UUID, now time.Time) (int, error) {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`, personID, now)
	return int(t.RowsAffected()), err
}

func (s *Store) ListSessions(ctx context.Context, personID uuid.UUID, now time.Time) ([]app.SessionInfo, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, coalesce(device_label, ''), aal, created_at, last_seen_at FROM session
WHERE person_id = $1 AND revoked_at IS NULL AND expires_at > $2 AND last_seen_at > $3 ORDER BY last_seen_at DESC`,
		personID, now, now.Add(-domain.SessionIdle))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.SessionInfo
	for rows.Next() {
		var i app.SessionInfo
		if err := rows.Scan(&i.ID, &i.DeviceLabel, &i.AAL, &i.CreatedAt, &i.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) PutPre(ctx context.Context, h []byte, data map[string]json.RawMessage, exp time.Time) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO pre_session (token_hash, data, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (token_hash) DO UPDATE SET data = EXCLUDED.data, expires_at = EXCLUDED.expires_at`, h, b, exp)
	return err
}

func (s *Store) GetPre(ctx context.Context, h []byte, now time.Time) (map[string]json.RawMessage, error) {
	var b []byte
	if err := s.q(ctx).QueryRow(ctx, `SELECT data FROM pre_session WHERE token_hash = $1 AND expires_at > $2`, h, now).Scan(&b); err != nil {
		return nil, notFound(err)
	}
	var m map[string]json.RawMessage
	return m, json.Unmarshal(b, &m)
}

func (s *Store) Hit(ctx context.Context, key string, window time.Duration, now time.Time) (int, error) {
	start := now.Truncate(window)
	var n int
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO rate_limit (key, window_start, count) VALUES ($1, $2, 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = rate_limit.count + 1 RETURNING count`, key, start).Scan(&n)
	return n, err
}

// Cleanup は期限切れの行を消す（定期実行）。
func (s *Store) Cleanup(ctx context.Context, now time.Time) error {
	for _, q := range []string{
		`DELETE FROM pre_session WHERE expires_at < $1::timestamptz`,
		`DELETE FROM rate_limit WHERE window_start < $1::timestamptz - interval '1 day'`,
		`DELETE FROM session WHERE expires_at < $1::timestamptz - interval '30 days' OR revoked_at < $1::timestamptz - interval '30 days'`,
	} {
		if _, err := s.q(ctx).Exec(ctx, q, now); err != nil {
			return fmt.Errorf("cleanup: %w", err)
		}
	}
	return nil
}

func ipPrefix(s string) *string {
	ip := net.ParseIP(s)
	if ip == nil {
		return nil
	}
	var out string
	if v4 := ip.To4(); v4 != nil {
		out = fmt.Sprintf("%s/24", v4.Mask(net.CIDRMask(24, 32)))
	} else {
		out = fmt.Sprintf("%s/48", ip.Mask(net.CIDRMask(48, 128)))
	}
	return &out
}

// UpsertAccount は KOS が渡した id の人を作るか、メールと表示名を更新する（PUT の同期）。
// 退会の人は変えず、メールが別の人のものなら ErrEmailTaken。
func (s *Store) UpsertAccount(ctx context.Context, id uuid.UUID, email, displayName string, now time.Time) (bool, error) {
	var inserted bool
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO account (id, email, display_name, status, is_admin, created_at, updated_at)
VALUES ($1, lower($2), $3, 'active', false, $4, $4)
ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, display_name = EXCLUDED.display_name,
  version = account.version + 1, updated_at = EXCLUDED.updated_at
  WHERE account.status <> 'withdrawn'
RETURNING (xmax = 0)`, id, email, displayName, now).Scan(&inserted)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrWithdrawnPerson
	}
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return false, domain.ErrEmailTaken
		}
		return false, err
	}
	return inserted, nil
}

// ActivateAccount はアクティベートの日時を、まだなければ now にする（既にあれば変えない）。
func (s *Store) ActivateAccount(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE account SET activated_at = coalesce(activated_at, $2), updated_at = $2 WHERE id = $1`, id, now)
	return err
}

// FederatedList は人の外部の ID の連携の一覧（連携の画面用）。
func (s *Store) FederatedList(ctx context.Context, personID uuid.UUID) ([]app.Federated, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, person_id, provider, tenant, subject, linked_at FROM federated_identity WHERE person_id = $1 ORDER BY provider`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Federated
	for rows.Next() {
		var f app.Federated
		if err := rows.Scan(&f.ID, &f.PersonID, &f.Provider, &f.Tenant, &f.Subject, &f.LinkedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFederated は人の連携を1つ外す（人の id と一致するものだけ）。
func (s *Store) DeleteFederated(ctx context.Context, personID, id uuid.UUID) error {
	t, err := s.q(ctx).Exec(ctx, `DELETE FROM federated_identity WHERE id = $1 AND person_id = $2`, id, personID)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

// CreatePerson は登録チケットで人を作る（有効な人として。Microsoft の初回のログインで作るので、アクティベート済み）。
func (s *Store) CreatePerson(ctx context.Context, email, displayName string, now time.Time) (*domain.Person, error) {
	id := uuid.New()
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO account (id, email, display_name, status, activated_at, created_at, updated_at)
VALUES ($1, lower($2), $3, 'active', $4, $4, $4)`, id, email, displayName, now)
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return nil, domain.ErrEmailTaken
		}
		return nil, err
	}
	return s.PersonByID(ctx, id)
}

// likeEscaper は ILIKE の特別な文字（\ % _）を、そのままの文字として探すための置き換え。
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// SearchPeople は名前かメールに q を含む人を、名前の順に探す。退会した人は含まない。
func (s *Store) SearchPeople(ctx context.Context, q string, limit int) ([]app.PersonHit, error) {
	pattern := "%" + likeEscaper.Replace(q) + "%"
	rows, err := s.q(ctx).Query(ctx, `SELECT id, display_name, email FROM account
WHERE status <> 'withdrawn' AND (display_name ILIKE $1 ESCAPE '\' OR email ILIKE $1 ESCAPE '\')
ORDER BY display_name, email LIMIT $2`, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonHit
	for rows.Next() {
		var h app.PersonHit
		if err := rows.Scan(&h.ID, &h.Name, &h.Email); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
