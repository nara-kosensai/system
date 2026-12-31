-- Buddycom の利用の許可の写し（KOSENSAI_ID_PLAN.md §4）。正は HR（system）で、HR が人ごとに「この人が使ってよい ID の一覧」を
-- PUT /api/v1/internal/buddycom/entitlements/{personId} で置き換える（全体の置き換え）。
-- SAML の応答はこの表だけで決める（HR が止まっても会期中のログインが止まらないように）。
-- 08-FR-20（使ってよい ID・配布期間）・08-FR-26（許可されたものだけ）・08-FR-30〜34（割り当ての種類）。
-- +goose Up
CREATE TABLE buddycom_entitlement (
  id                 uuid PRIMARY KEY,                       -- HR の割り当て（buddycom_grant）の id
  person_id          uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  login_id           text NOT NULL CHECK (login_id <> ''),   -- '@' より前（学籍番号・教員・共用の ID）
  kind               text NOT NULL CHECK (kind IN ('personal', 'teacher', 'shared')),
  display_name       text NOT NULL DEFAULT '',
  department_name    text,                                   -- 共用の ID の管理部門の名前（なければ NULL）
  valid_from         timestamptz NOT NULL,
  valid_until        timestamptz,
  approved           boolean NOT NULL,                       -- HR の承認（08-FR-26）。偽なら使えない
  revoked            boolean NOT NULL DEFAULT false,         -- HR の取り消し。真なら使えない
  -- 配布期間（HR が決めた、この割り当ての窓）。NULL は、その側に制限がないこと
  distribution_from  timestamptz,
  distribution_until timestamptz,
  synced_at          timestamptz NOT NULL,
  CHECK (valid_until IS NULL OR valid_until > valid_from),
  CHECK (distribution_until IS NULL OR distribution_from IS NULL OR distribution_until > distribution_from)
);
CREATE INDEX buddycom_entitlement_person_idx ON buddycom_entitlement (person_id);

-- テナントのドメイン（NameID の @ より後ろ）。1行だけ
CREATE TABLE buddycom_tenant (
  id     smallint PRIMARY KEY CHECK (id = 1),
  domain text NOT NULL CHECK (domain <> '')
);

-- ログインの記録（発行・拒否。応答と同じトランザクションで書く）。identity_id は許可の写しの id（拒否のときは NULL もありうる）
CREATE TABLE buddycom_login (
  id           uuid PRIMARY KEY,
  identity_id  uuid,
  person_id    uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  result       text NOT NULL DEFAULT 'issued' CHECK (result IN ('issued', 'denied')),
  reason       text,
  session_id   uuid,
  at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX buddycom_login_person_idx ON buddycom_login (person_id, at DESC);

-- +goose Down
DROP TABLE buddycom_login;
DROP TABLE buddycom_tenant;
DROP TABLE buddycom_entitlement;
