-- ログインを Kosensai ID（services/accounts）の OIDC に移す（KOSENSAI_ID_PLAN.md §5 の 3）。
-- HR のセッションは、Kosensai ID のセッションの sid（クライアントごと）と acr を持つ（Back-Channel Logout の対象・保証レベル）。
-- 受けた Back-Channel Logout とアカウントのイベントの jti は、再送の重複を捨てるために期限まで持つ。
-- +goose Up
ALTER TABLE session ADD COLUMN oidc_sid text;       -- accounts の sid（NULL なら HR の要素で作ったセッション）
ALTER TABLE session ADD COLUMN oidc_acr text;       -- aal1 / aal2（ID トークンの acr）
ALTER TABLE session ADD COLUMN oidc_id_token text;  -- RP 起点のログアウトの id_token_hint（機密）
CREATE INDEX session_oidc_sid_idx ON session (oidc_sid) WHERE revoked_at IS NULL AND oidc_sid IS NOT NULL;

CREATE TABLE rp_received_jti (
  jti        text PRIMARY KEY,
  kind       text NOT NULL CHECK (kind IN ('logout', 'event')),
  expires_at timestamptz NOT NULL
);
CREATE INDEX rp_received_jti_expires_idx ON rp_received_jti (expires_at);

-- 退会（withdrawn）は accounts から届く（account.withdrawn）
ALTER TABLE person DROP CONSTRAINT person_status_check;
ALTER TABLE person ADD CONSTRAINT person_status_check
  CHECK (status IN ('invited', 'active', 'suspended', 'dormant', 'withdrawn'));

-- +goose Down
ALTER TABLE person DROP CONSTRAINT person_status_check;
ALTER TABLE person ADD CONSTRAINT person_status_check
  CHECK (status IN ('invited', 'active', 'suspended', 'dormant'));
DROP TABLE rp_received_jti;
DROP INDEX session_oidc_sid_idx;
ALTER TABLE session DROP COLUMN oidc_id_token;
ALTER TABLE session DROP COLUMN oidc_acr;
ALTER TABLE session DROP COLUMN oidc_sid;
