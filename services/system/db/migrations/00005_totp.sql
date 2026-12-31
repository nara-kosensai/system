-- 2段階認証（SPEC-05 §4）。シークレットは crypto.Envelope（用途 totp）で封じ、リカバリーコードは SHA-256 で持つ。
-- +goose Up
CREATE TABLE totp_factor (
  person_id     uuid PRIMARY KEY REFERENCES person (id) ON DELETE CASCADE,
  secret_enc    bytea NOT NULL,
  digits        smallint NOT NULL DEFAULT 6,
  period        smallint NOT NULL DEFAULT 30,
  algorithm     text NOT NULL DEFAULT 'SHA1',
  last_used_step bigint,
  failed_count  int NOT NULL DEFAULT 0,
  locked_until  timestamptz,
  confirmed_at  timestamptz,               -- null は登録中（未確定）
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE recovery_code (
  id          uuid PRIMARY KEY,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  code_hash   bytea NOT NULL,
  used_at     timestamptz,
  generation  int NOT NULL
);
CREATE INDEX recovery_code_person_idx ON recovery_code (person_id, generation);

-- +goose Down
DROP TABLE recovery_code;
DROP TABLE totp_factor;
