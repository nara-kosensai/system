-- 模擬店のレジ（SPEC-21 §5）の段2: 注文・明細・進みの記録。支払いはアプリの外で扱うので記録しない（SPEC-21 §1）。
-- +goose Up
CREATE TABLE pos_order (
  id             uuid PRIMARY KEY,  -- 端末で作る UUID v7（冪等。21-FR-25）
  shop_id        uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  business_day   date NOT NULL,     -- 日本時間の営業日
  seq            int NOT NULL,      -- 営業日の通し番号
  number         int NOT NULL CHECK (number BETWEEN 1 AND 999),  -- 呼び出し番号
  source         text NOT NULL CHECK (source IN ('register', 'mobile')),
  kitchen_status text NOT NULL CHECK (kitchen_status IN ('received', 'cooking', 'ready', 'served', 'cancelled')),
  total          int NOT NULL CHECK (total >= 0),  -- メニューの価格からの合計（日ごとの売上に使う）
  public_token_hash bytea UNIQUE,   -- モバイルの注文だけ（段4）
  actor          text NOT NULL,
  ready_at       timestamptz,
  served_at      timestamptz,
  cancelled_at   timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (shop_id, business_day, seq)
);
CREATE INDEX pos_order_open_idx ON pos_order (shop_id, created_at) WHERE kitchen_status IN ('received', 'cooking', 'ready');
CREATE INDEX pos_order_day_idx ON pos_order (shop_id, business_day) WHERE kitchen_status <> 'cancelled';

CREATE TABLE pos_order_item (
  id            uuid PRIMARY KEY,
  order_id      uuid NOT NULL REFERENCES pos_order (id) ON DELETE CASCADE,
  line          int NOT NULL,
  product_id    uuid NOT NULL REFERENCES pos_product (id),
  name          text NOT NULL,
  unit_price    int NOT NULL CHECK (unit_price >= 0),
  qty           int NOT NULL CHECK (qty > 0),
  needs_kitchen boolean NOT NULL,
  done_at       timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (order_id, line)
);
CREATE INDEX pos_order_item_product_idx ON pos_order_item (product_id);

CREATE TABLE pos_order_event (
  id         bigserial PRIMARY KEY,
  order_id   uuid NOT NULL REFERENCES pos_order (id) ON DELETE CASCADE,
  kind       text NOT NULL,  -- created・cooking・ready・served・reverted・item_done・item_undone・cancelled
  actor      text NOT NULL,
  detail     jsonb,
  at         timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_order_event_order_idx ON pos_order_event (order_id, id);

-- +goose Down
DROP TABLE pos_order_event;
DROP TABLE pos_order_item;
DROP TABLE pos_order;
