-- AI アプリ（Gemini CLI・Claude Code など）から、領収書の PDF を送るための一度だけの送り先（MCP のツールが発行する）。
-- 2026-12-30 の決定。秘密の値は SHA-256 だけを持ち、使ったら used_at を入れる（一度だけ）。
-- +goose Up

CREATE TABLE mcp_upload_token (
  token_hash      bytea PRIMARY KEY,            -- 送り先の値の SHA-256（値そのものは持たない）
  person_id       uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  fiscal_year_id  uuid NOT NULL,
  receipt_id      uuid NOT NULL,
  expires_at      timestamptz NOT NULL,         -- 発行から10分
  used_at         timestamptz,                  -- 使った時刻（一度だけ）
  created_at      timestamptz NOT NULL
);
CREATE INDEX mcp_upload_token_person_idx ON mcp_upload_token (person_id);

-- RLS（09-FR-20〜23）: 本人の行だけ。送られてきた値での参照は、システムの権限（tx.WithSystem）で行う
ALTER TABLE mcp_upload_token ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_upload_token FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_upload_token_own ON mcp_upload_token FOR ALL
  USING (app_bypass() OR person_id = app_person())
  WITH CHECK (app_bypass() OR person_id = app_person());

-- +goose Down
DROP TABLE mcp_upload_token;
