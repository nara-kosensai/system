package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// RecordDPoPJTI は DPoP の証明の jti を覚える。新しければ true（同じ jti があれば false。06-FR-14）。
func (s *Store) RecordDPoPJTI(ctx context.Context, jti string, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO dpop_jti (jti, seen_at) VALUES ($1, $2) ON CONFLICT DO NOTHING`, jti, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RecordSessionClient は、セッションとクライアントの対応を一度だけ作る（既にあれば何もしない。06-FR-41）。
func (s *Store) RecordSessionClient(ctx context.Context, r app.SessionClientRow) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO oidc_session_client (session_id, client_id, person_id, sid, created_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, r.SessionID, r.ClientID, r.PersonID, r.SID, r.CreatedAt)
	return err
}

// SessionClientBySID は、クライアントが受け取った sid から、セッションを引く（id_token_hint の sid。06-FR-40）。
func (s *Store) SessionClientBySID(ctx context.Context, clientID, sid string) (app.SessionClientRow, error) {
	var r app.SessionClientRow
	err := s.q(ctx).QueryRow(ctx, `SELECT session_id, client_id, person_id, sid, created_at, logged_out_at
		FROM oidc_session_client WHERE client_id = $1 AND sid = $2`, clientID, sid).
		Scan(&r.SessionID, &r.ClientID, &r.PersonID, &r.SID, &r.CreatedAt, &r.LoggedOutAt)
	if err != nil {
		return app.SessionClientRow{}, notFound(err)
	}
	return r, nil
}

// PendingSessionClientsForSession は、そのセッションでまだログアウトを送っていない対応の一覧。
func (s *Store) PendingSessionClientsForSession(ctx context.Context, session uuid.UUID) ([]app.SessionClientRow, error) {
	return s.pendingSessionClients(ctx, `WHERE session_id = $1 AND logged_out_at IS NULL`, session)
}

// PendingSessionClientsForPerson は、その人のセッションでまだログアウトを送っていない対応の一覧。
func (s *Store) PendingSessionClientsForPerson(ctx context.Context, person uuid.UUID) ([]app.SessionClientRow, error) {
	return s.pendingSessionClients(ctx, `WHERE person_id = $1 AND logged_out_at IS NULL`, person)
}

func (s *Store) pendingSessionClients(ctx context.Context, where string, arg uuid.UUID) ([]app.SessionClientRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT session_id, client_id, person_id, sid, created_at, logged_out_at
		FROM oidc_session_client `+where+` ORDER BY created_at, client_id`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.SessionClientRow
	for rows.Next() {
		var r app.SessionClientRow
		if err := rows.Scan(&r.SessionID, &r.ClientID, &r.PersonID, &r.SID, &r.CreatedAt, &r.LoggedOutAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkLoggedOut は、そのクライアントへログアウトを送り終えたことを記録する。
func (s *Store) MarkLoggedOut(ctx context.Context, session uuid.UUID, clientID string, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE oidc_session_client SET logged_out_at = $3 WHERE session_id = $1 AND client_id = $2`,
		session, clientID, at)
	return err
}

// RevokeForPerson は、その人のリフレッシュトークンとアクセストークンをすべて失効させる（06-FR-15）。
func (s *Store) RevokeForPerson(ctx context.Context, person uuid.UUID, at time.Time) (int, int, error) {
	r, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`, person, at)
	if err != nil {
		return 0, 0, err
	}
	a, err := s.q(ctx).Exec(ctx, `UPDATE oidc_token SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`, person, at)
	if err != nil {
		return 0, 0, err
	}
	return int(r.RowsAffected()), int(a.RowsAffected()), nil
}

// RevokeForSession は、そのセッションから出したリフレッシュトークンとアクセストークンを失効させる（06-FR-40・41）。
func (s *Store) RevokeForSession(ctx context.Context, session uuid.UUID, at time.Time) (int, int, error) {
	r, err := s.q(ctx).Exec(ctx, `UPDATE oidc_refresh_token SET revoked_at = $2 WHERE session_id = $1 AND revoked_at IS NULL`, session, at)
	if err != nil {
		return 0, 0, err
	}
	a, err := s.q(ctx).Exec(ctx, `UPDATE oidc_token SET revoked_at = $2 WHERE session_id = $1 AND revoked_at IS NULL`, session, at)
	if err != nil {
		return 0, 0, err
	}
	return int(r.RowsAffected()), int(a.RowsAffected()), nil
}
