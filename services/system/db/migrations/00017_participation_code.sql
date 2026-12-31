-- 参加コード（SPEC-10 10-FR-73）と、コードでの所属の申請。コードは平文を持たず、SHA-256 のハッシュだけを持つ。
-- +goose Up
CREATE TABLE participation_code (
  participation_id  uuid PRIMARY KEY REFERENCES participation (id) ON DELETE CASCADE,
  code_hash         bytea NOT NULL,
  expires_at        timestamptz NOT NULL,
  created_at        timestamptz NOT NULL
);

CREATE TABLE membership_request (
  id               uuid PRIMARY KEY,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  requested_at     timestamptz NOT NULL,
  UNIQUE (participation_id, person_id)
);

-- +goose Down
DROP TABLE membership_request;
DROP TABLE participation_code;
