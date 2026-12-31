-- コメント（SPEC-11 11-FR-40・41）。改訂 × 項目（JSON Pointer。全体は NULL）に紐づく。返信はスレッドになり、根のコメントを解決できる。
-- +goose Up
CREATE TABLE comment (
  id          uuid PRIMARY KEY,
  revision_id uuid NOT NULL REFERENCES revision (id) ON DELETE CASCADE,
  pointer     text,
  parent_id   uuid REFERENCES comment (id) ON DELETE CASCADE,
  author_id   uuid NOT NULL REFERENCES person (id),
  body        text NOT NULL CHECK (length(btrim(body)) > 0),
  resolved_at timestamptz,
  created_at  timestamptz NOT NULL
);
CREATE INDEX comment_revision_idx ON comment (revision_id);

-- +goose Down
DROP TABLE comment;
