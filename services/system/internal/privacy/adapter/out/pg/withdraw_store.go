package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/privacy/app"
	"github.com/fumikun/hr/services/system/internal/privacy/domain"
)

// WithdrawStore は app.WithdrawStore の PostgreSQL 実装（19-FR-64 の退会）。
type WithdrawStore struct{ R *tx.PgxRunner }

var _ app.WithdrawStore = (*WithdrawStore)(nil)

// NewWithdrawStore は WithdrawStore を作る。
func NewWithdrawStore(r *tx.PgxRunner) *WithdrawStore { return &WithdrawStore{R: r} }

func (s *WithdrawStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *WithdrawStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// Withdraw は人を匿名化する。名前・メール・個人の入力（年度の情報・受信箱）を消し、KOS のセッションを全部失効させる。
// ログインの手段（パスキー・認証アプリ・外部のアカウント）は accounts が消す（withdraw を先に呼ぶ）。承認の記録（誰がいつ承認したか）と提出の記録は残す。
// 最後の管理者は退会できない（管理者がいなくなるため）。団体のただ一人の代表者も、別の代表者を決めるまで退会できない（10-FR-53）。
func (s *WithdrawStore) Withdraw(ctx context.Context, personID uuid.UUID, now time.Time) error {
	q := s.q(ctx)
	var isAdmin bool
	if err := q.QueryRow(ctx, `SELECT is_admin FROM person WHERE id = $1 AND status <> 'dormant'`, personID).Scan(&isAdmin); err != nil {
		return domain.ErrWithdrawNotAllowed
	}
	if isAdmin {
		var others int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM person WHERE is_admin AND status = 'active' AND id <> $1`, personID).Scan(&others); err != nil {
			return err
		}
		if others == 0 {
			return domain.ErrLastAdmin
		}
	}
	if err := s.checkRepresentative(ctx, personID); err != nil {
		return err
	}
	anon := fmt.Sprintf("withdrawn-%s@invalid", personID.String())
	// 退会した人が担当のお問い合わせは、担当を外す。書き込みは残す（23-FR-15 の添付と同じく、やり取りの記録は消さない）
	if err := tx.Bypass(ctx, func(ctx context.Context) error {
		_, err := q.Exec(ctx, `UPDATE inquiry SET assignee_id = NULL WHERE assignee_id = $1`, personID)
		return err
	}); err != nil {
		return fmt.Errorf("privacy: withdraw: %w", err)
	}
	steps := []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM session WHERE person_id = $1`, []any{personID}},
		// この人を代理していた管理者の行も消す（退会した人を代理し続けないように）
		{`DELETE FROM session_acting WHERE person_id = $1`, []any{personID}},
		// AI アプリ（MCP）の接続も消す（SPEC-24。セッションと同じく、退会で使えなくなる）
		{`DELETE FROM mcp_connection WHERE person_id = $1`, []any{personID}},
		// AI アプリから領収書の PDF を送るための、一度だけ使える値も消す
		{`DELETE FROM mcp_upload_token WHERE person_id = $1`, []any{personID}},
		// ステージング環境に入れる人（SPEC-26）からも外す。Cloudflare へは定期の仕事が写す
		{`DELETE FROM staging_access_member WHERE person_id = $1`, []any{personID}},
		// Microsoft Entra ID に直接つないだときの、Entra のアカウントとの結び付け（退会では人の対応を消す）
		{`DELETE FROM person_microsoft WHERE person_id = $1`, []any{personID}},
		// アイコンの写真（Microsoft アカウントの写真を取り込んだもの）も消す
		{`DELETE FROM person_photo WHERE person_id = $1`, []any{personID}},
		{`DELETE FROM person_term WHERE person_id = $1`, []any{personID}},
		{`DELETE FROM inbox_push_subscription WHERE person_id = $1`, []any{personID}},
		{`DELETE FROM inbox_channel_pref WHERE person_id = $1`, []any{personID}},
		{`DELETE FROM inbox_item WHERE person_id = $1`, []any{personID}},
		{`UPDATE person SET email = $2, display_name = '退会した人', status = 'dormant', is_admin = false, admin_since = NULL,
			version = version + 1, updated_at = $3 WHERE id = $1`, []any{personID, anon, now}},
	}
	for _, st := range steps {
		if _, err := q.Exec(ctx, st.sql, st.args...); err != nil {
			return fmt.Errorf("privacy: withdraw: %w", err)
		}
	}
	return nil
}

// checkRepresentative は、動いている参加の代表者なら ErrRepresentative を返す（代表者を変えられるのは管理者だけ。10-FR-53）。
// 代表者の増減は directory の LockRepresentatives と同じ鍵で直列にする（確かめている間に代表者になる変更と、すれ違わない）。
func (s *WithdrawStore) checkRepresentative(ctx context.Context, personID uuid.UUID) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('representatives:' || x.id, 0))
FROM (SELECT participation_id::text AS id FROM membership WHERE person_id = $1 AND role = 'representative' ORDER BY 1) x`, personID); err != nil {
			return err
		}
		var rep bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM membership m
  JOIN participation pa ON pa.id = m.participation_id
  JOIN fiscal_year fy ON fy.id = pa.fiscal_year_id
  WHERE m.person_id = $1 AND m.role = 'representative'
    AND fy.status <> 'archived' AND pa.status NOT IN ('rejected', 'ended', 'settled'))`,
			personID).Scan(&rep); err != nil {
			return err
		}
		if rep {
			return domain.ErrRepresentative
		}
		return nil
	})
}
