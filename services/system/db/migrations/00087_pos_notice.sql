-- 模擬店のお知らせ（SPEC-21 21-FR-74）: 委員会から店舗の担当へ。SPEC-12 の受信箱に入れるとともに、店舗の画面に未読の印を出すために残す。
-- +goose Up
CREATE TABLE pos_notice (
  id          uuid PRIMARY KEY,
  shop_id     uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  title       text NOT NULL CHECK (title <> ''),
  body        text NOT NULL CHECK (body <> ''),
  sent_by     uuid NOT NULL REFERENCES person (id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_notice_shop_idx ON pos_notice (shop_id, created_at DESC);

-- 読んだ印（人ごと）。未読は、ない人の分
CREATE TABLE pos_notice_read (
  notice_id   uuid NOT NULL REFERENCES pos_notice (id) ON DELETE CASCADE,
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  read_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (notice_id, person_id)
);

-- +goose Down
DROP TABLE pos_notice_read;
DROP TABLE pos_notice;
