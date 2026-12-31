-- 受信箱の項目の配信（SPEC-12 12-FR-10・11）。今はメールだけ。失敗は指数バックオフで最大5回まで。
-- +goose Up
CREATE TABLE inbox_delivery (
  id              uuid PRIMARY KEY,
  item_id         uuid NOT NULL REFERENCES inbox_item (id) ON DELETE CASCADE,
  channel         text NOT NULL CHECK (channel IN ('email')),
  status          text NOT NULL CHECK (status IN ('pending', 'sent', 'failed')),
  attempts        integer NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL,
  last_error      text NOT NULL DEFAULT '',
  sent_at         timestamptz,
  UNIQUE (item_id, channel)
);
CREATE INDEX inbox_delivery_due_idx ON inbox_delivery (next_attempt_at) WHERE status = 'pending';

-- +goose Down
DROP TABLE inbox_delivery;
