package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// FederatedProviders は人が連携している外部のアカウントの提供元の名前（重複なし・名前の順）。ID は返さない。
func (s *Store) FederatedProviders(ctx context.Context, personID uuid.UUID) ([]string, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT provider FROM federated_identity WHERE person_id = $1 ORDER BY provider`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// WithdrawAccount は人の退会（匿名化）を、呼び出し側のトランザクションの中で行う。
// 全セッションを失効させ、OIDC のトークン・同意を失効・削除し、パスキー・認証アプリ・リカバリーコード・外部の連携・
// Buddycom の割り当てを消す。メールと表示名は匿名化の値にし、状態を withdrawn にする。
// セッションの RP への通知（Back-Channel Logout）のために、oidc_session_client の行は残す（配信の後で通知が終わる）。
// 既に退会していれば何も変えず false を返す（冪等）。人がいなければ ErrNotFound。
func (s *Store) WithdrawAccount(ctx context.Context, id uuid.UUID, anonEmail, anonName string, now time.Time) (bool, error) {
	q := s.q(ctx)
	var status string
	err := q.QueryRow(ctx, `SELECT status FROM account WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	// 失効（revoked_at）は時刻を使い、削除は人の id だけを使う
	revoke := []string{
		`UPDATE session SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`,
		`UPDATE oidc_refresh_token SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`,
		`UPDATE oidc_token SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`,
	}
	for _, sql := range revoke {
		if _, err := q.Exec(ctx, sql, id, now); err != nil {
			return false, err
		}
	}
	deletes := []string{
		`DELETE FROM oidc_consent WHERE person_id = $1`,
		`DELETE FROM oidc_auth_request WHERE person_id = $1`,
		`DELETE FROM passkey WHERE person_id = $1`,
		`DELETE FROM totp_factor WHERE person_id = $1`,
		`DELETE FROM recovery_code WHERE person_id = $1`,
		`DELETE FROM federated_identity WHERE person_id = $1`,
		`DELETE FROM buddycom_entitlement WHERE person_id = $1`,
	}
	for _, sql := range deletes {
		if _, err := q.Exec(ctx, sql, id); err != nil {
			return false, err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE account SET email = $2, display_name = $3, status = 'withdrawn', is_admin = false,
		admin_since = NULL, webauthn_user_handle = NULL, version = version + 1, updated_at = $4 WHERE id = $1`,
		id, anonEmail, anonName, now); err != nil {
		return false, err
	}
	return status != string(domain.StatusWithdrawn), nil
}
