-- OpenID Connect の Provider（SPEC-06 フェーズ1〜3。06-FR-01〜15・30〜31・40〜41・50〜54）。
-- 元は services/system の 00076・00077・00079（person を account に。サービスの token（client_credentials）のための service を足す）。
-- +goose Up
-- クライアント（06-FR-51）。機密は client_secret_basic か private_key_jwt、公開は none。
-- service は、サービスどうしの呼び出し（client_credentials。accounts:* のスコープだけ）に使うクライアント（機密で private_key_jwt のみ）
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
  auth_method               text NOT NULL,
  secret_hash               text,                                  -- Argon2id（06-FR-52）
  jwks                      jsonb,
  fedcm_origins             text[] NOT NULL DEFAULT '{}',
  access_token_ttl          interval NOT NULL DEFAULT '10 minutes' CHECK (access_token_ttl > interval '0'),
  require_par               boolean NOT NULL DEFAULT false,
  allowed_resources         text[] NOT NULL DEFAULT '{}',
  service                   boolean NOT NULL DEFAULT false,
  disabled_at               timestamptz,
  created_at                timestamptz NOT NULL DEFAULT now(),
  updated_at                timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT oidc_client_auth_method_check CHECK (auth_method IN ('client_secret_basic', 'private_key_jwt', 'none')),
  CONSTRAINT oidc_client_check CHECK (
    (kind = 'confidential' AND ((auth_method = 'client_secret_basic' AND secret_hash IS NOT NULL AND jwks IS NULL)
                             OR (auth_method = 'private_key_jwt' AND secret_hash IS NULL AND jwks IS NOT NULL)))
    OR (kind = 'public' AND auth_method = 'none' AND secret_hash IS NULL AND jwks IS NULL)),
  CONSTRAINT oidc_client_service_check CHECK (NOT service OR (kind = 'confidential' AND auth_method = 'private_key_jwt'))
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
CREATE UNIQUE INDEX oidc_signing_key_one_active ON oidc_signing_key ((state)) WHERE state = 'active';
CREATE UNIQUE INDEX oidc_signing_key_one_next ON oidc_signing_key ((state)) WHERE state = 'next';

-- 認可要求（保留・回答済み）。params は要求の中身（スコープ・redirect_uri・PKCE など）
CREATE TABLE oidc_auth_request (
  id          uuid PRIMARY KEY,
  client_id   text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  params      jsonb NOT NULL,
  person_id   uuid REFERENCES account (id) ON DELETE CASCADE,
  session_id  uuid,
  auth_time   timestamptz,
  acr         text,
  amr         text[] NOT NULL DEFAULT '{}',
  answered_at timestamptz,
  consent_at  timestamptz,                                -- 同意の画面で確かめたか（prompt=consent。06-FR-30）
  created_at  timestamptz NOT NULL,
  expires_at  timestamptz NOT NULL
);
CREATE INDEX oidc_auth_request_expires_idx ON oidc_auth_request (expires_at);

-- 認可コード（06-FR-06）。SHA-256 を保存する。60秒・1回限り
CREATE TABLE oidc_code (
  code_hash       bytea PRIMARY KEY,
  auth_request_id uuid NOT NULL REFERENCES oidc_auth_request (id) ON DELETE CASCADE,
  issued_at       timestamptz NOT NULL,
  expires_at      timestamptz NOT NULL,
  used_at         timestamptz
);
CREATE INDEX oidc_code_request_idx ON oidc_code (auth_request_id);

-- 発行したアクセストークン（jti の記録。取り消しとユーザー情報の照合に使う。06-FR-06・12・14）
-- client_credentials のトークンは人がいないので、この表には書かない（検証は署名・aud・exp・scope と、クライアントの有効性で行う）
CREATE TABLE oidc_token (
  jti             uuid PRIMARY KEY,
  auth_request_id uuid REFERENCES oidc_auth_request (id) ON DELETE CASCADE,
  client_id       text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  person_id       uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  session_id      uuid,
  scopes          text[] NOT NULL,
  audience        text[] NOT NULL,
  issued_at       timestamptz NOT NULL,
  expires_at      timestamptz NOT NULL,
  revoked_at      timestamptz,
  cnf_jkt         text
);
CREATE INDEX oidc_token_request_idx ON oidc_token (auth_request_id);
CREATE INDEX oidc_token_person_idx ON oidc_token (person_id);

-- 作成した機密クライアントの秘密（平文）を、申請した管理者に一度だけ渡すための封じた箱（06-FR-52）。24時間で消す
CREATE TABLE oidc_client_secret_reveal (
  dual_id      uuid PRIMARY KEY REFERENCES dual_control_request (id),
  requested_by uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  client_id    text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  sealed       bytea NOT NULL,
  created_at   timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL
);
CREATE INDEX oidc_client_secret_reveal_expires_idx ON oidc_client_secret_reveal (expires_at);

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
  person_id         uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  session_id        uuid,
  auth_request_id   uuid,
  scopes            text[] NOT NULL,
  audience          text[] NOT NULL,
  issued_at         timestamptz NOT NULL,
  idle_expires_at   timestamptz NOT NULL,
  family_expires_at timestamptz NOT NULL,
  used_at           timestamptz,
  revoked_at        timestamptz,
  dpop_jkt          text
);
CREATE INDEX oidc_refresh_token_family_idx ON oidc_refresh_token (family_id);
CREATE INDEX oidc_refresh_token_person_client_idx ON oidc_refresh_token (person_id, client_id);
CREATE INDEX oidc_refresh_token_request_idx ON oidc_refresh_token (auth_request_id);

-- 同意（人 × クライアント。06-FR-30・31）。取り消すとリフレッシュトークンも失効する
CREATE TABLE oidc_consent (
  person_id  uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  client_id  text NOT NULL REFERENCES oidc_client (id) ON DELETE CASCADE,
  scopes     text[] NOT NULL,
  granted_at timestamptz NOT NULL,
  PRIMARY KEY (person_id, client_id)
);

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
  person_id     uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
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
DROP TABLE oidc_consent;
DROP TABLE oidc_refresh_token;
DROP TABLE oidc_pairwise_key;
DROP TABLE oidc_assertion_jti;
DROP TABLE oidc_pushed_request;
DROP TABLE oidc_client_secret_reveal;
DROP TABLE oidc_token;
DROP TABLE oidc_code;
DROP TABLE oidc_auth_request;
DROP TABLE oidc_signing_key;
DROP TABLE oidc_client;
