-- SAML の IdP（SPEC-08 08-FR-01〜11・40・41・42・51）。SP の登録・署名鍵・応答の二重送信の防止・保留の要求・
-- 証明書の期限の通知・非常時の CSV。元は services/system の 00074・00075（accounts の表に合わせて person を account に）。
-- +goose Up
CREATE TABLE saml_sp (
  id              uuid PRIMARY KEY,
  name            text NOT NULL CHECK (name <> ''),              -- 画面に出す名前（Buddycom）
  entity_id       text NOT NULL UNIQUE CHECK (entity_id <> ''),  -- 'Buddycom'
  acs_url         text NOT NULL CHECK (acs_url <> ''),           -- 完全一致で照合する
  name_id_format  text NOT NULL,
  sign_response   boolean NOT NULL DEFAULT true,
  sign_assertion  boolean NOT NULL DEFAULT true,
  sp_cert_pem     text,                                          -- AuthnRequest の署名検証用（任意）
  disabled_at     timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

-- AuthnRequest の ID の記録（10分で掃除）。answered_at は応答を一度だけ返すためのもの（08-FR-09）
CREATE TABLE saml_request_seen (
  sp_id       uuid NOT NULL REFERENCES saml_sp (id) ON DELETE CASCADE,
  request_id  text NOT NULL,
  seen_at     timestamptz NOT NULL DEFAULT now(),
  answered_at timestamptz,
  PRIMARY KEY (sp_id, request_id)
);
CREATE INDEX saml_request_seen_seen_idx ON saml_request_seen (seen_at);

-- 署名鍵。秘密鍵は crypto.Envelope（用途 saml）で封じる（08-FR-40）
CREATE TABLE saml_signing_key (
  id               uuid PRIMARY KEY,
  private_key_enc  bytea NOT NULL,
  cert_pem         text NOT NULL,
  not_before       timestamptz NOT NULL,
  not_after        timestamptz NOT NULL,
  state            text NOT NULL CHECK (state IN ('next', 'active', 'retired')),
  created_at       timestamptz NOT NULL DEFAULT now()
);
-- 現役は1つ、準備中（次）は1つ（08-FR-42）
CREATE UNIQUE INDEX saml_signing_key_active_key ON saml_signing_key ((state)) WHERE state = 'active';
CREATE UNIQUE INDEX saml_signing_key_next_key ON saml_signing_key ((state)) WHERE state = 'next';

-- 保留中の AuthnRequest（SPA の選択画面に渡す。ID は推測できない uuid）
CREATE TABLE saml_pending (
  id             uuid PRIMARY KEY,
  sp_id          uuid NOT NULL REFERENCES saml_sp (id) ON DELETE CASCADE,
  request_id     text NOT NULL,
  relay_state    text NOT NULL DEFAULT '',
  acs_url        text NOT NULL,
  name_id        text NOT NULL DEFAULT '',
  person_id      uuid REFERENCES account (id) ON DELETE CASCADE, -- 最初に開いた本人
  denied_reason  text,
  answered_at    timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL
);
CREATE INDEX saml_pending_expires_idx ON saml_pending (expires_at);

-- 証明書の期限の通知の記録（鍵ごと・日数ごとに一度だけ。08-FR-41）
CREATE TABLE saml_cert_notice (
  key_id   uuid NOT NULL REFERENCES saml_signing_key (id) ON DELETE CASCADE,
  days     integer NOT NULL CHECK (days > 0),
  sent_at  timestamptz NOT NULL,
  PRIMARY KEY (key_id, days)
);

-- +goose Down
DROP TABLE saml_cert_notice;
DROP TABLE saml_pending;
DROP TABLE saml_signing_key;
DROP TABLE saml_request_seen;
DROP TABLE saml_sp;
