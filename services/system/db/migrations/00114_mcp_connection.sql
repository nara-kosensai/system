-- 管理者が AI アプリ（MCP）から KOS を使うための接続（SPEC-24）。2026-12-29 の決定。
-- +goose Up

-- 一つの行が、一つの許可（認可コード → アクセストークンとリフレッシュトークン）。秘密の値は SHA-256 だけを持つ
CREATE TABLE mcp_connection (
  id                    uuid PRIMARY KEY,
  person_id             uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  redirect_uri          text NOT NULL CHECK (char_length(redirect_uri) <= 2000),
  code_hash             bytea UNIQUE,                 -- 使ったら NULL にする（一度だけ）
  code_challenge        text NOT NULL,                -- PKCE（S256）
  code_expires_at       timestamptz NOT NULL,
  access_hash           bytea UNIQUE,
  access_expires_at     timestamptz,
  refresh_hash          bytea UNIQUE,
  refresh_prev_hash     bytea UNIQUE,                 -- 一つ前のリフレッシュトークン（使い回しを見つける）
  refresh_expires_at    timestamptz,
  created_at            timestamptz NOT NULL,
  last_used_at          timestamptz,
  revoked_at            timestamptz
);
CREATE INDEX mcp_connection_person_idx ON mcp_connection (person_id);

-- RLS（09-FR-20〜23）: 本人の行だけ。トークンでの参照はシステムの接続（tx.WithSystem）で行う
ALTER TABLE mcp_connection ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_connection FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_connection_own ON mcp_connection FOR ALL
  USING (app_bypass() OR person_id = app_person())
  WITH CHECK (app_bypass() OR person_id = app_person());

-- +goose Down
DROP TABLE mcp_connection;
