-- SAML の鍵の更新・期限の通知・非常時の CSV（SPEC-08 08-FR-41・42・51）
-- +goose Up
-- 準備中の鍵は1つだけ（08-FR-42）
CREATE UNIQUE INDEX saml_signing_key_next_key ON saml_signing_key ((state)) WHERE state = 'next';

-- 証明書の期限の通知の記録（鍵ごと・日数ごとに一度だけ。08-FR-41）
CREATE TABLE saml_cert_notice (
  key_id   uuid NOT NULL REFERENCES saml_signing_key (id) ON DELETE CASCADE,
  days     integer NOT NULL CHECK (days > 0),
  sent_at  timestamptz NOT NULL,
  PRIMARY KEY (key_id, days)
);

-- 非常時のパスワード付き CSV（08-FR-51）。中身は crypto.Envelope（buddycom 鍵）で封じ、一度だけ取り出したら消す。
-- dual_id は二者承認の申請の id（承認されたときに作る）。24時間で消す。
CREATE TABLE buddycom_emergency_csv (
  dual_id       uuid PRIMARY KEY REFERENCES dual_control_request (id),
  requested_by  uuid NOT NULL REFERENCES person (id),
  sealed        bytea NOT NULL,
  created_at    timestamptz NOT NULL,
  expires_at    timestamptz NOT NULL
);
CREATE INDEX buddycom_emergency_csv_expires_idx ON buddycom_emergency_csv (expires_at);

-- +goose Down
DROP TABLE buddycom_emergency_csv;
DROP TABLE saml_cert_notice;
DROP INDEX saml_signing_key_next_key;
