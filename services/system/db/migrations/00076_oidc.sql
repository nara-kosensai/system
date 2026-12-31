-- OpenID Connect の Provider（SPEC-06 06-FR-01〜13・50〜54。フェーズ1）
-- +goose Up
-- クライアント（06-FR-51）。機密は client_secret_basic と secret_hash、公開は none と secret_hash なし
CREATE TABLE oidc_client (
  id                        text PRIMARY KEY,                      -- client_id
  name                      text NOT NULL,
  logo_url                  text,
  kind                      text NOT NULL CHECK (kind IN ('confidential', 'public')),
  first_party               boolean NOT NULL DEFAULT false,
  redirect_uris             text[] NOT NULL CHECK (cardinality(redirect_uris) > 0),
  post_logout_redirect_uris text[] NOT NULL DEFAULT '{}',
  backchannel_logout_uri    text,
  allowed_scopes            text[] NOT NULL,
  subject_type              text NOT NULL DEFAULT 'pairwise' CHECK (subject_type IN ('pairwise', 'public')),
  sector_id                 text NOT NULL,
  auth_method               text NOT NULL CHECK (auth_method IN ('client_secret_basic', 'none')),
  secret_hash               text,                                  -- Argon2id（06-FR-52）
  jwks                      jsonb,
  fedcm_origins             text[] NOT NULL DEFAULT '{}',
  access_token_ttl          interval NOT NULL DEFAULT '10 minutes' CHECK (access_token_ttl > interval '0'),
  disabled_at              timestamptz,
  created_at                timestamptz NOT NULL DEFAULT now(),
  updated_at                timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'confidential' AND auth_method = 'client_secret_basic' AND secret_hash IS NOT NULL)
      OR (kind = 'public' AND auth_method = 'none' AND secret_hash IS NULL))
);

-- 署名鍵（ES256。06-FR-53）。秘密鍵は crypto.Envelope（purpose oidc）で封じる
CREATE TABLE oidc_signing_key (
  kid          text PRIMARY KEY,
  alg          text NOT NULL DEFAULT 'ES256' CHECK (alg = 'ES256'),
  public_jwk   jsonb NOT NULL,
  private_enc  bytea NOT NULL,
  state        text NOT NULL CHECK (state IN ('next', 'active', 'retired')),
  created_at   timestamptz NOT NULL,
  activated_at timestamptz,
  retired_at   timestamptz
);
-- 現役は1つ、準備中（次）は1つ
CREATE UNIQUE INDEX oidc_signing_key_one_active ON oidc_signing_key ((state)) WHERE state = 'active';
CREATE UNIQUE INDEX oidc_signing_key_one_next ON oidc_signing_key ((state)) WHERE state = 'next';

-- 認可要求（保留・回答済み）。params は要求の中身（スコープ・redirect_uri・PKCE など）
CREATE TABLE oidc_auth_request (
  id          uuid PRIMARY KEY,
  client_id   text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  params      jsonb NOT NULL,
  person_id   uuid REFERENCES person (id) ON DELETE CASCADE,
  session_id  uuid,
  auth_time   timestamptz,
  acr         text,
  amr         text[] NOT NULL DEFAULT '{}',
  answered_at timestamptz,
  created_at  timestamptz NOT NULL,
  expires_at  timestamptz NOT NULL
);
CREATE INDEX oidc_auth_request_expires_idx ON oidc_auth_request (expires_at);

-- 認可コード（06-FR-06）。コードそのものは保存せず SHA-256 を保存する。60秒・1回限り
CREATE TABLE oidc_code (
  code_hash       bytea PRIMARY KEY,
  auth_request_id uuid NOT NULL REFERENCES oidc_auth_request (id) ON DELETE CASCADE,
  issued_at       timestamptz NOT NULL,
  expires_at      timestamptz NOT NULL,
  used_at         timestamptz
);
CREATE INDEX oidc_code_request_idx ON oidc_code (auth_request_id);

-- 発行したアクセストークン（jti の記録。取り消しとユーザー情報の照合に使う。06-FR-06・12）
CREATE TABLE oidc_token (
  jti             uuid PRIMARY KEY,
  auth_request_id uuid REFERENCES oidc_auth_request (id) ON DELETE CASCADE,
  client_id       text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  person_id       uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  session_id      uuid,
  scopes          text[] NOT NULL,
  audience        text[] NOT NULL,
  issued_at       timestamptz NOT NULL,
  expires_at      timestamptz NOT NULL,
  revoked_at      timestamptz
);
CREATE INDEX oidc_token_request_idx ON oidc_token (auth_request_id);
CREATE INDEX oidc_token_person_idx ON oidc_token (person_id);

-- 作成した機密クライアントの秘密（平文）を、申請した管理者に一度だけ渡すための封じた箱（06-FR-52）。24時間で消す
CREATE TABLE oidc_client_secret_reveal (
  dual_id      uuid PRIMARY KEY REFERENCES dual_control_request (id),
  requested_by uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  client_id    text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  sealed       bytea NOT NULL,
  created_at   timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL
);
CREATE INDEX oidc_client_secret_reveal_expires_idx ON oidc_client_secret_reveal (expires_at);

-- +goose Down
DROP TABLE oidc_client_secret_reveal;
DROP TABLE oidc_token;
DROP TABLE oidc_code;
DROP TABLE oidc_auth_request;
DROP INDEX oidc_signing_key_one_next;
DROP INDEX oidc_signing_key_one_active;
DROP TABLE oidc_signing_key;
DROP TABLE oidc_client;
