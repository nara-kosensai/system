-- Buddycom の ID と割り当て（SPEC-08 08-FR-30〜32・34）。学籍番号の人は自動で割り当て、教員・共用は管理者が期間つきで割り当てる。
-- buddycom_accounts はパスワードの配布のために残す。
-- +goose Up
CREATE TABLE buddycom_identity (
  id            uuid PRIMARY KEY,
  login_id      text NOT NULL UNIQUE CHECK (login_id <> ''),        -- '@' より前（学籍番号・教員・共用の ID）
  kind          text NOT NULL CHECK (kind IN ('personal', 'teacher', 'shared')),
  display_name  text NOT NULL DEFAULT '',
  department_id uuid REFERENCES department (id),                     -- 共用の ID の管理部門
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE buddycom_grant (
  id          uuid PRIMARY KEY,
  identity_id uuid NOT NULL REFERENCES buddycom_identity (id) ON DELETE CASCADE,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  valid_from  timestamptz NOT NULL,
  valid_until timestamptz,
  reason      text NOT NULL DEFAULT '',
  granted_by  uuid REFERENCES person (id),                           -- NULL は自動（学籍番号による）
  granted_at  timestamptz NOT NULL DEFAULT now(),
  revoked_at  timestamptz,
  revoked_by  uuid REFERENCES person (id),
  CHECK (valid_until IS NULL OR valid_until > valid_from)
);
-- 学籍番号による自動の割り当ては、ID ごとに有効なものが1つだけ
CREATE UNIQUE INDEX buddycom_grant_auto_active_key ON buddycom_grant (identity_id)
  WHERE granted_by IS NULL AND revoked_at IS NULL;
CREATE INDEX buddycom_grant_person_idx ON buddycom_grant (person_id);

-- ログインの記録（SAML の応答のたびに入れる。今は書く人がいない）
CREATE TABLE buddycom_login (
  id          uuid PRIMARY KEY,
  identity_id uuid NOT NULL REFERENCES buddycom_identity (id) ON DELETE CASCADE,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX buddycom_login_person_idx ON buddycom_login (person_id, at DESC);

-- +goose Down
DROP TABLE buddycom_login;
DROP TABLE buddycom_grant;
DROP TABLE buddycom_identity;
