-- ログインの手段の見直し（2026-12-20 の決定）。メールのワンタイムコードでのログインは取りやめる。
-- Microsoft（最初のログイン）・Google・GitHub（連携している人だけ）・パスキー。
-- 2つ目の確認（TOTP・パスキー）が要るのは「人の権限が一般の人より上」の人（elevated）と、Kosensai ID の管理者。
-- 招待は HR が持つ。HR が「この属性で作る」と保証した人は、署名つきの登録チケット（signup ticket）で Microsoft から自分で登録する。
-- +goose Up

-- HR が設定する「権限が上（2つ目の確認が要る）」の印（INTERNAL API: PUT /internal/accounts/{id}/elevated）
ALTER TABLE account ADD COLUMN elevated boolean NOT NULL DEFAULT false;

-- Google と GitHub は人ごとに1つまで（Microsoft は 00001 で1つまで）
CREATE UNIQUE INDEX federated_identity_person_provider ON federated_identity (person_id, provider)
  WHERE provider IN ('google', 'github');

-- セッション・認可要求に、登録チケット（HR の招待の id）を残す。Microsoft の登録・ログインの間だけの値
ALTER TABLE session ADD COLUMN signup_invite text;
ALTER TABLE oidc_auth_request ADD COLUMN signup_invite text; -- 認可要求の中で、ログインがチケットと一致したときの値（ID トークン sign_up クレーム）

-- 登録チケットの jti（1回限り）。使ったときの記録（期限が過ぎたら消してよい）
CREATE TABLE signup_ticket_use (
  jti        text PRIMARY KEY,
  invite     text NOT NULL,
  client_id  text NOT NULL,
  used_at    timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL
);

-- メールのワンタイムコード（ログイン・招待・回復で使っていた）は使わなくなる
DROP TABLE email_otp;

-- +goose Down
CREATE TABLE email_otp (
  id          uuid PRIMARY KEY,
  email       text NOT NULL,
  code_mac    bytea NOT NULL,
  purpose     text NOT NULL CHECK (purpose IN ('login', 'invitation', 'step_up')),
  attempts    int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  consumed_at timestamptz
);
CREATE INDEX email_otp_email_idx ON email_otp (email, purpose, created_at DESC);
DROP TABLE signup_ticket_use;
ALTER TABLE oidc_auth_request DROP COLUMN signup_invite;
ALTER TABLE session DROP COLUMN signup_invite;
DROP INDEX federated_identity_person_provider;
ALTER TABLE account DROP COLUMN elevated;
