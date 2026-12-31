-- 受信箱の Web Push（SPEC-12 12-FR-13）。購読は端末ごと。410・404 が返った購読は消す。
-- +goose Up
ALTER TABLE inbox_delivery DROP CONSTRAINT inbox_delivery_channel_check;
ALTER TABLE inbox_delivery ADD CONSTRAINT inbox_delivery_channel_check CHECK (channel IN ('email', 'push'));

CREATE TABLE inbox_push_subscription (
  id          uuid PRIMARY KEY,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  endpoint    text NOT NULL UNIQUE,
  p256dh      text NOT NULL,
  auth        text NOT NULL,
  created_at  timestamptz NOT NULL
);
CREATE INDEX inbox_push_subscription_person_idx ON inbox_push_subscription (person_id);

-- +goose Down
DROP TABLE inbox_push_subscription;
DELETE FROM inbox_delivery WHERE channel = 'push';
ALTER TABLE inbox_delivery DROP CONSTRAINT inbox_delivery_channel_check;
ALTER TABLE inbox_delivery ADD CONSTRAINT inbox_delivery_channel_check CHECK (channel IN ('email'));
