-- 模擬店のレジ（SPEC-21）の段4: モバイルオーダーとできあがりの Push 通知（21-FR-50〜57）。
-- 来場者の個人情報は持たない。端末は来場者の端末が作った乱数のハッシュだけで見分ける。
-- +goose Up
ALTER TABLE pos_order ADD COLUMN device_hash bytea;  -- モバイルの注文だけ（同じ端末の未受け取りの上限。21-FR-56）
CREATE INDEX pos_order_device_idx ON pos_order (device_hash, business_day) WHERE device_hash IS NOT NULL;

-- できあがりの Push の購読（21-FR-53）。注文に結びつけ、受け渡し・取り消しから1日で消す
CREATE TABLE pos_push_subscription (
  id          uuid PRIMARY KEY,
  order_id    uuid NOT NULL REFERENCES pos_order (id) ON DELETE CASCADE,
  endpoint    text NOT NULL,
  p256dh      text NOT NULL,
  auth        text NOT NULL,
  notified_at timestamptz,  -- できあがりを送った
  reminded_at timestamptz,  -- もう一度知らせた（21-FR-54）
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (order_id, endpoint)
);
CREATE INDEX pos_push_subscription_remind_idx ON pos_push_subscription (order_id) WHERE reminded_at IS NULL;

-- +goose Down
DROP TABLE pos_push_subscription;
DROP INDEX pos_order_device_idx;
ALTER TABLE pos_order DROP COLUMN device_hash;
