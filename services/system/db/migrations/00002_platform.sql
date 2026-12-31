-- 基盤の表（SPEC-01 §5）
-- +goose Up
CREATE TABLE outbox_events (
  id              uuid PRIMARY KEY,
  topic           text NOT NULL,                 -- 例: documents.submission.approved
  aggregate_id    uuid NOT NULL,
  payload         jsonb NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  dispatched_at   timestamptz,
  attempts        int NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  last_error      text
);
CREATE INDEX outbox_events_pending_idx ON outbox_events (next_attempt_at) WHERE dispatched_at IS NULL;

-- 購読者ごとの配信済みの記録。購読者の処理と同じトランザクションで書くので、DB への副作用は1回だけになる
CREATE TABLE outbox_deliveries (
  event_id     uuid NOT NULL REFERENCES outbox_events (id) ON DELETE CASCADE,
  subscriber   text NOT NULL,
  delivered_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (event_id, subscriber)
);

-- +goose Down
DROP TABLE outbox_deliveries;
DROP TABLE outbox_events;
