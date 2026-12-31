-- OpenID Connect の Provider のフェーズ2（SPEC-06 06-FR-03・08・11〜13・30・31）
-- +goose Up
-- 認証方式に private_key_jwt を足す（機密は共有の秘密か、登録した JWKS のどちらか）
ALTER TABLE oidc_client DROP CONSTRAINT oidc_client_auth_method_check;
ALTER TABLE oidc_client DROP CONSTRAINT oidc_client_check;
ALTER TABLE oidc_client ADD CONSTRAINT oidc_client_auth_method_check
  CHECK (auth_method IN ('client_secret_basic', 'private_key_jwt', 'none'));
ALTER TABLE oidc_client ADD CONSTRAINT oidc_client_check CHECK (
  (kind = 'confidential' AND ((auth_method = 'client_secret_basic' AND secret_hash IS NOT NULL AND jwks IS NULL)
                           OR (auth_method = 'private_key_jwt' AND secret_hash IS NULL AND jwks IS NOT NULL)))
  OR (kind = 'public' AND auth_method = 'none' AND secret_hash IS NULL AND jwks IS NULL));
-- 機密は PAR を必須にする（06-FR-03）。許すリソース（RFC 8707）
ALTER TABLE oidc_client ADD COLUMN require_par boolean NOT NULL DEFAULT false;
ALTER TABLE oidc_client ADD COLUMN allowed_resources text[] NOT NULL DEFAULT '{}';

-- 同意の画面で確かめたかどうか（prompt=consent のため。06-FR-30）
ALTER TABLE oidc_auth_request ADD COLUMN consent_at timestamptz;

-- 押し付けの要求（PAR。06-FR-03）。request_uri はハッシュで持つ。60秒・1回限り
CREATE TABLE oidc_pushed_request (
  request_uri_hash bytea PRIMARY KEY,
  client_id        text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  params           text NOT NULL,
  created_at       timestamptz NOT NULL,
  expires_at       timestamptz NOT NULL,
  used_at          timestamptz
);
CREATE INDEX oidc_pushed_request_expires_idx ON oidc_pushed_request (expires_at);

-- private_key_jwt の jti の記録（リプレイの検知。exp の後も60秒残す。06-FR-08）
CREATE TABLE oidc_assertion_jti (
  client_id  text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  jti        text NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (client_id, jti)
);
CREATE INDEX oidc_assertion_jti_expires_idx ON oidc_assertion_jti (expires_at);

-- 仮名の sub の HMAC の鍵（一度だけ作り、封じて置く。回したら sub が全部変わるので回さない。06-FR-11）
CREATE TABLE oidc_pairwise_key (
  id         smallint PRIMARY KEY CHECK (id = 1),
  sealed     bytea NOT NULL,
  created_at timestamptz NOT NULL
);

-- リフレッシュトークン（06-FR-13）。保存するのはハッシュ。系列（family）の最長は30日、無操作は14日
CREATE TABLE oidc_refresh_token (
  id                uuid PRIMARY KEY,
  family_id         uuid NOT NULL,
  token_hash        bytea NOT NULL UNIQUE,
  client_id         text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  person_id         uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  session_id        uuid,
  auth_request_id   uuid,
  scopes            text[] NOT NULL,
  audience          text[] NOT NULL,
  issued_at         timestamptz NOT NULL,
  idle_expires_at   timestamptz NOT NULL,
  family_expires_at timestamptz NOT NULL,
  used_at           timestamptz,
  revoked_at        timestamptz
);
CREATE INDEX oidc_refresh_token_family_idx ON oidc_refresh_token (family_id);
CREATE INDEX oidc_refresh_token_person_client_idx ON oidc_refresh_token (person_id, client_id);
CREATE INDEX oidc_refresh_token_request_idx ON oidc_refresh_token (auth_request_id);

-- 同意（人 × クライアント。06-FR-30・31）。取り消すとリフレッシュトークンも失効する
CREATE TABLE oidc_consent (
  person_id  uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  client_id  text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  scopes     text[] NOT NULL,
  granted_at timestamptz NOT NULL,
  PRIMARY KEY (person_id, client_id)
);

-- +goose Down
DROP TABLE oidc_consent;
DROP TABLE oidc_refresh_token;
DROP TABLE oidc_pairwise_key;
DROP TABLE oidc_assertion_jti;
DROP TABLE oidc_pushed_request;
ALTER TABLE oidc_auth_request DROP COLUMN consent_at;
ALTER TABLE oidc_client DROP COLUMN allowed_resources;
ALTER TABLE oidc_client DROP COLUMN require_par;
ALTER TABLE oidc_client DROP CONSTRAINT oidc_client_check;
ALTER TABLE oidc_client DROP CONSTRAINT oidc_client_auth_method_check;
ALTER TABLE oidc_client ADD CONSTRAINT oidc_client_auth_method_check CHECK (auth_method IN ('client_secret_basic', 'none'));
ALTER TABLE oidc_client ADD CONSTRAINT oidc_client_check CHECK (
  (kind = 'confidential' AND auth_method = 'client_secret_basic' AND secret_hash IS NOT NULL)
  OR (kind = 'public' AND auth_method = 'none' AND secret_hash IS NULL));
