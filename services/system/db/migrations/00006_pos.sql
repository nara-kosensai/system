-- 模擬店のレジ（SPEC-21 §5）の段1: 店舗・担当者・カテゴリ・商品・在庫の増減。
-- +goose Up
CREATE TABLE pos_shop (
  id                 uuid PRIMARY KEY,
  participation_id   uuid UNIQUE,  -- SPEC-10 の参加（台帳ができるまでは null。できたら外部キーを足す）
  code               text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9-]{2,32}$'),
  name               text NOT NULL,
  place              text,
  status             text NOT NULL DEFAULT 'preparing' CHECK (status IN ('preparing', 'open', 'paused', 'closed')),
  mobile_enabled     boolean NOT NULL DEFAULT false,
  mobile_queue_limit int CHECK (mobile_queue_limit > 0),
  settings           jsonb NOT NULL DEFAULT '{}',
  locked             text[] NOT NULL DEFAULT '{}',  -- 委員会が固定した項目（prices・products・mobile）
  version            int NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE pos_shop_member (
  shop_id    uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  person_id  uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  role       text NOT NULL CHECK (role IN ('manager', 'staff')),
  source     text NOT NULL DEFAULT 'manual' CHECK (source IN ('directory', 'manual')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (shop_id, person_id)
);
CREATE INDEX pos_shop_member_person_idx ON pos_shop_member (person_id);

CREATE TABLE pos_category (
  id         uuid PRIMARY KEY,
  shop_id    uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  name       text NOT NULL,
  sort       int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_category_shop_idx ON pos_category (shop_id, sort);

CREATE TABLE pos_product (
  id            uuid PRIMARY KEY,
  shop_id       uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  category_id   uuid REFERENCES pos_category (id) ON DELETE SET NULL,
  name          text NOT NULL,
  price         int NOT NULL CHECK (price >= 0),
  sort          int NOT NULL DEFAULT 0,
  needs_kitchen boolean NOT NULL DEFAULT true,
  mobile        boolean NOT NULL DEFAULT true,
  visible       boolean NOT NULL DEFAULT true,
  sold_out      boolean NOT NULL DEFAULT false,
  stock         int CHECK (stock >= 0),  -- null は数えない
  version       int NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_product_shop_idx ON pos_product (shop_id, sort);

CREATE TABLE pos_stock_log (
  id         uuid PRIMARY KEY,
  product_id uuid NOT NULL REFERENCES pos_product (id) ON DELETE CASCADE,
  delta      int NOT NULL,
  stock      int NOT NULL,  -- 増減のあとの残数
  reason     text NOT NULL CHECK (reason IN ('order', 'cancel', 'restock', 'waste', 'correct')),
  order_id   uuid,
  actor      text NOT NULL,  -- person:<uuid>・device:<uuid>・public
  at         timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_stock_log_product_idx ON pos_stock_log (product_id, at);

-- +goose Down
DROP TABLE pos_stock_log;
DROP TABLE pos_product;
DROP TABLE pos_category;
DROP TABLE pos_shop_member;
DROP TABLE pos_shop;
