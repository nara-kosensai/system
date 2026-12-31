-- 受信箱（SPEC-12 12-FR-01・03）。やること（完了で閉じる）とお知らせの二種類。人ごとに持つ。
-- +goose Up
CREATE TABLE inbox_item (
  id          uuid PRIMARY KEY,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  kind        text NOT NULL CHECK (kind IN ('todo', 'notice')),
  title       text NOT NULL,
  body        text NOT NULL DEFAULT '',
  link        text NOT NULL DEFAULT '',
  due_at      timestamptz,
  priority    integer NOT NULL DEFAULT 0 CHECK (priority IN (0, 1)),
  source      text NOT NULL,
  created_at  timestamptz NOT NULL,
  read_at     timestamptz,
  done_at     timestamptz
);
CREATE INDEX inbox_item_person_idx ON inbox_item (person_id, created_at DESC);

-- +goose Down
DROP TABLE inbox_item;
