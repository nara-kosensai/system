-- SAML の IdP（SPEC-08 08-FR-01〜11・40・§5）。SP の登録・署名鍵・応答の二重送信の防止・ログインの記録（拒否を含む）。
-- +goose Up
-- buddycom_login に発行・拒否の記録を足す。拒否は ID がないこともあるので identity_id を任意にする
ALTER TABLE buddycom_login ALTER COLUMN identity_id DROP NOT NULL;
ALTER TABLE buddycom_login ADD COLUMN IF NOT EXISTS result text NOT NULL DEFAULT 'issued' CHECK (result IN ('issued', 'denied'));
ALTER TABLE buddycom_login ADD COLUMN IF NOT EXISTS reason text;
ALTER TABLE buddycom_login ADD COLUMN IF NOT EXISTS session_id uuid;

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
-- 現役の鍵は1つだけ
CREATE UNIQUE INDEX saml_signing_key_active_key ON saml_signing_key ((state)) WHERE state = 'active';

-- 保留中の AuthnRequest（SPA の選択画面に渡す。ID は推測できない uuid）
CREATE TABLE saml_pending (
  id             uuid PRIMARY KEY,
  sp_id          uuid NOT NULL REFERENCES saml_sp (id) ON DELETE CASCADE,
  request_id     text NOT NULL,
  relay_state    text NOT NULL DEFAULT '',
  acs_url        text NOT NULL,
  name_id        text NOT NULL DEFAULT '',                      -- AuthnRequest の Subject/NameID（既定の選択に使う）
  person_id      uuid REFERENCES person (id) ON DELETE CASCADE, -- 最初に開いた本人
  denied_reason  text,
  answered_at    timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL
);
CREATE INDEX saml_pending_expires_idx ON saml_pending (expires_at);

-- +goose Down
DROP TABLE saml_pending;
DROP TABLE saml_signing_key;
DROP TABLE saml_request_seen;
DROP TABLE saml_sp;
ALTER TABLE buddycom_login DROP COLUMN IF EXISTS session_id;
ALTER TABLE buddycom_login DROP COLUMN IF EXISTS reason;
ALTER TABLE buddycom_login DROP COLUMN IF EXISTS result;
