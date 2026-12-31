// Package pg はセッション（session・pre_session・rp_received_jti の表）の保存。表は KOS と POS で共用で、移行は services/system が持つ。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/sessions"
)

// Store は sessions.Store の実装。RP の途中の状態（pre_session）と受けたトークンの記録（jti）も持つ。
type Store struct{ R *tx.PgxRunner }

func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ sessions.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return session.ErrNotFound
	}
	return err
}

func mustOne(n int64) error {
	if n == 0 {
		return session.ErrNotFound
	}
	return nil
}

// PersonCols は人の列（ScanPerson が読む順）
const PersonCols = `id, legacy_id, email, display_name, affiliation, status, is_admin, admin_since`

// ScanPerson は PersonCols の列を人にする。
func ScanPerson(row pgx.Row) (*session.Person, error) {
	var p session.Person
	var id uuid.UUID
	var aff, st string
	if err := row.Scan(&id, &p.LegacyID, &p.Email, &p.DisplayName, &aff, &st, &p.IsAdmin, &p.AdminSince); err != nil {
		return nil, notFound(err)
	}
	p.ID, p.Affiliation, p.Status = id, session.Affiliation(aff), session.Status(st)
	return &p, nil
}

func (s *Store) PersonByID(ctx context.Context, id uuid.UUID) (*session.Person, error) {
	return ScanPerson(s.q(ctx).QueryRow(ctx, `SELECT `+PersonCols+` FROM person WHERE id = $1`, id))
}

// Activated は Hono の activationOf と同じ規則（管理者・幹部・本人・所属部門のどれか）。
func (s *Store) Activated(ctx context.Context, p *session.Person, now time.Time) (bool, error) {
	if p.IsAdmin {
		return true, nil
	}
	if p.LegacyID == nil {
		// 旧 users に無い人（今後の招待など）は person の activated_at だけで決める
		var ok bool
		err := s.q(ctx).QueryRow(ctx, `SELECT activated_at IS NOT NULL AND activated_at <= $2 FROM person WHERE id = $1`, p.ID, now).Scan(&ok)
		return ok, notFound(err)
	}
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `
SELECT u.is_admin
    OR EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.kind = 'manager')
    OR (u.activated_at IS NOT NULL AND u.activated_at <= $2)
    OR EXISTS (SELECT 1 FROM user_roles r JOIN departments d ON d.id = r.department_id
               WHERE r.user_id = u.id AND d.activated_at IS NOT NULL AND d.activated_at <= $2)
FROM users u WHERE u.id = $1`, *p.LegacyID, now).Scan(&ok)
	return ok, notFound(err)
}

func (s *Store) InsertSession(ctx context.Context, ss *session.Session, h []byte, ip string) error {
	ft, err := json.Marshal(ss.FactorTimes)
	if err != nil {
		return err
	}
	var sid, acr, idt *string
	if ss.OIDC != nil {
		sid, acr, idt = &ss.OIDC.SID, strPtr(string(ss.OIDC.ACR)), &ss.OIDC.IDToken
	}
	realm := ss.Realm
	if realm == "" {
		realm = session.RealmHR
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO session (id, token_hash, person_id, amr, aal, auth_time, factor_times, device_label, ip_prefix, created_at, last_seen_at, expires_at, oidc_sid, oidc_acr, oidc_id_token, realm)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::inet,$10,$11,$12,$13,$14,$15,$16)`,
		uuid.UUID(ss.ID), h, uuid.UUID(ss.PersonID), amrStrings(ss.AMR), string(ss.AAL), ss.AuthTime, ft, ss.DeviceLabel, ipPrefix(ip), ss.CreatedAt, ss.LastSeenAt, ss.ExpiresAt, sid, acr, idt, realm)
	return err
}

// UpdateOIDCLogin は再認証のあとの値（auth_time・acr・amr・sid・id_token）を書く。人のセッションに限る。
func (s *Store) UpdateOIDCLogin(ctx context.Context, sessionID, personID uuid.UUID, l *session.OIDCLogin, authTime time.Time, aal session.AAL, amr []session.Factor) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET oidc_sid = $3, oidc_acr = $4, oidc_id_token = $5, auth_time = $6, aal = $7, amr = $8,
  factor_times = jsonb_build_object('oidc', $6::timestamptz)
WHERE id = $1 AND person_id = $2 AND revoked_at IS NULL`,
		sessionID, personID, l.SID, string(l.ACR), l.IDToken, authTime, string(aal), amrStrings(amr))
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

// RevokeRealmSessions は人の、realm の口のセッションを全部失効させる。失効した数を返す。
func (s *Store) RevokeRealmSessions(ctx context.Context, personID uuid.UUID, realm string, now time.Time) (int, error) {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $3 WHERE person_id = $1 AND realm = $2 AND revoked_at IS NULL`, personID, realm, now)
	return int(t.RowsAffected()), err
}

// RevokeSessionsBySID は Kosensai ID の sid のセッションを全部失効させる（Back-Channel Logout）。失効した数を返す。
func (s *Store) RevokeSessionsBySID(ctx context.Context, sid string, now time.Time) (int, error) {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $2 WHERE oidc_sid = $1 AND revoked_at IS NULL`, sid, now)
	return int(t.RowsAffected()), err
}

// SetMicrosoftLinked は学校の Microsoft の連携の有無を入れる（Kosensai ID の写し。10-FR-73）。
func (s *Store) SetMicrosoftLinked(ctx context.Context, id uuid.UUID, linked bool) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE person SET microsoft_linked = $2 WHERE id = $1`, id, linked)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) SessionByTokenHash(ctx context.Context, h []byte) (*sessions.Row, error) {
	var p session.Person
	var pidd uuid.UUID
	var aff, st string
	ss, cols := scanSession([]any{&pidd, &p.LegacyID, &p.Email, &p.DisplayName, &aff, &st, &p.IsAdmin, &p.AdminSince})
	err := s.q(ctx).QueryRow(ctx, `SELECT `+sessionCols+`, p.id, p.legacy_id, p.email, p.display_name, p.affiliation, p.status, p.is_admin, p.admin_since
FROM session s JOIN person p ON p.id = s.person_id WHERE s.token_hash = $1`, h).Scan(cols...)
	if err != nil {
		return nil, notFound(err)
	}
	if err := finishSession(ss, cols); err != nil {
		return nil, err
	}
	p.ID, p.Affiliation, p.Status = pidd, session.Affiliation(aff), session.Status(st)
	return &sessions.Row{Session: ss, Person: &p}, nil
}

func (s *Store) SessionByID(ctx context.Context, id uuid.UUID) (*session.Session, error) {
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

func (s *Store) RevokeSession(ctx context.Context, personID, id uuid.UUID, now time.Time) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $3 WHERE id = $2 AND person_id = $1 AND revoked_at IS NULL`, personID, id, now)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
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

// RecordJTI は受けたトークン（logout・event）の jti を、期限まで記録する。新しければ true（重複は false）。
func (s *Store) RecordJTI(ctx context.Context, jti, kind string, expires time.Time) (bool, error) {
	t, err := s.q(ctx).Exec(ctx, `INSERT INTO rp_received_jti (jti, kind, expires_at) VALUES ($1, $2, $3) ON CONFLICT (jti) DO NOTHING`, jti, kind, expires)
	if err != nil {
		return false, err
	}
	return t.RowsAffected() == 1, nil
}

func amrStrings(fs []session.Factor) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = string(f)
	}
	return out
}

func strPtr(s string) *string { return &s }

func scanSession(dst []any) (*session.Session, []any) {
	ss := &session.Session{}
	var id, pid uuid.UUID
	var amr []string
	var aal string
	var ft []byte
	var sid, acr, idt string
	cols := []any{&id, &pid, &amr, &aal, &ss.AuthTime, &ft, &ss.DeviceLabel, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt, &ss.RevokedAt, &sid, &acr, &idt, &ss.Realm}
	return ss, append(cols, dst...)
}

func finishSession(ss *session.Session, cols []any) error {
	ss.ID = *cols[0].(*uuid.UUID)
	ss.PersonID = *cols[1].(*uuid.UUID)
	for _, a := range *cols[2].(*[]string) {
		ss.AMR = append(ss.AMR, session.Factor(a))
	}
	ss.AAL = session.AAL(*cols[3].(*string))
	if sid := *cols[11].(*string); sid != "" {
		ss.OIDC = &session.OIDCLogin{SID: sid, ACR: session.AAL(*cols[12].(*string)), IDToken: *cols[13].(*string), AMR: amrOut(ss.AMR)}
	}
	return json.Unmarshal(*cols[5].(*[]byte), &ss.FactorTimes)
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

// amrOut は保存した amr（要素の名前）を文字列の一覧にする（RP のセッションの amr）。
func amrOut(fs []session.Factor) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, string(f))
	}
	return out
}

const sessionCols = `s.id, s.person_id, s.amr, s.aal, s.auth_time, s.factor_times, coalesce(s.device_label, ''), s.created_at, s.last_seen_at, s.expires_at, s.revoked_at, coalesce(s.oidc_sid, ''), coalesce(s.oidc_acr, ''), coalesce(s.oidc_id_token, ''), s.realm`
