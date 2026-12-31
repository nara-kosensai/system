-- 招待（SPEC-03 の 03-FR-40〜41）。トークンは SHA-256 のハッシュだけを持つ。1回限り。
-- +goose Up
CREATE TABLE invitation (
  id           uuid PRIMARY KEY,
  email        text NOT NULL,                           -- 宛先（小文字）
  purpose      text NOT NULL CHECK (purpose IN ('registration', 'recovery')),
  affiliation  text NOT NULL CHECK (affiliation IN ('student', 'teacher', 'external')),
  invited_by   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,
  expires_at   timestamptz NOT NULL,
  used_at      timestamptz,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (email = lower(email))
);
CREATE INDEX invitation_email_idx ON invitation (email);

-- +goose Down
DROP TABLE invitation;
