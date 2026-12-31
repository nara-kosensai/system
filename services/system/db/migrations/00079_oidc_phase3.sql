-- OpenID Connect の Provider のフェーズ3（SPEC-06 06-FR-14・15・40・41）
-- +goose Up
-- DPoP の鍵の thumbprint（cnf.jkt）。なければ bearer（06-FR-14）
ALTER TABLE oidc_token ADD COLUMN cnf_jkt text;
ALTER TABLE oidc_refresh_token ADD COLUMN dpop_jkt text;

-- DPoP 証明の jti（60秒の重複を拒む。06-FR-14）。掃除は Cleanup
CREATE TABLE dpop_jti (
  jti     text PRIMARY KEY,
  seen_at timestamptz NOT NULL
);
CREATE INDEX dpop_jti_seen_idx ON dpop_jti (seen_at);

-- 人がどのクライアントに、どのセッション（sid）で SSO したか（06-FR-41）。sid は SessionSID（セッションの id の派生）
CREATE TABLE oidc_session_client (
  session_id    uuid NOT NULL,
  client_id     text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  person_id     uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  sid           text NOT NULL,
  created_at    timestamptz NOT NULL,
  logged_out_at timestamptz,
  PRIMARY KEY (session_id, client_id),
  UNIQUE (client_id, sid)
);
CREATE INDEX oidc_session_client_person_idx ON oidc_session_client (person_id) WHERE logged_out_at IS NULL;

-- +goose Down
DROP TABLE oidc_session_client;
DROP TABLE dpop_jti;
ALTER TABLE oidc_refresh_token DROP COLUMN dpop_jkt;
ALTER TABLE oidc_token DROP COLUMN cnf_jkt;
