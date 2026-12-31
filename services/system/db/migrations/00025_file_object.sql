-- 添付ファイル（SPEC-11 11-FR-50〜53）。保存先はインターフェース（今は DB の中。本番は後で差し替える）。
-- +goose Up
CREATE TABLE file_object (
  id            uuid PRIMARY KEY,
  owner_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  name          text NOT NULL,
  kind          text NOT NULL,
  size          bigint NOT NULL CHECK (size >= 0),
  sha256        text NOT NULL,
  status        text NOT NULL CHECK (status IN ('pending', 'scanning', 'clean', 'rejected')),
  reject_reason text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL,
  updated_at    timestamptz NOT NULL
);

CREATE TABLE file_blob (
  file_id uuid PRIMARY KEY REFERENCES file_object (id) ON DELETE CASCADE,
  data    bytea NOT NULL
);

-- +goose Down
DROP TABLE file_blob;
DROP TABLE file_object;
