-- 模擬店のレジ（SPEC-21）の段3: リアルタイムの通知の記録。SSE の再接続で Last-Event-ID から取りこぼしを埋める（21-NFR-02）。
-- 1日より古いものは定期的に消す。
-- +goose Up
CREATE TABLE pos_event (
  id         bigserial PRIMARY KEY,
  shop_id    uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  kind       text NOT NULL,  -- order・product・catalog・shop
  payload    jsonb NOT NULL,
  at         timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_event_shop_idx ON pos_event (shop_id, id);
CREATE INDEX pos_event_at_idx ON pos_event (at);

-- +goose Down
DROP TABLE pos_event;
