-- 模擬店のレジ（SPEC-21）の段5: 共用端末（21-FR-03）。レジ・キッチン・呼び出し表示のどれかに用途を限ったタブレットなど。
-- 店長が6桁の登録コード（10分・1回限り）を出し、端末で入れると、店舗と用途に限った Cookie（最長7日）を渡す。
-- コードと端末の秘密の値は SHA-256 のハッシュだけを持つ。
-- +goose Up
CREATE TABLE pos_device (
  id           uuid PRIMARY KEY,
  shop_id      uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  purpose      text NOT NULL CHECK (purpose IN ('register', 'kitchen', 'display')),
  name         text NOT NULL,
  token_hash   bytea NOT NULL UNIQUE,
  created_by   uuid REFERENCES person (id) ON DELETE SET NULL,
  last_seen_at timestamptz,
  expires_at   timestamptz NOT NULL,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pos_device_shop_idx ON pos_device (shop_id, created_at);

CREATE TABLE pos_device_pairing (
  id         uuid PRIMARY KEY,
  shop_id    uuid NOT NULL REFERENCES pos_shop (id) ON DELETE CASCADE,
  purpose    text NOT NULL CHECK (purpose IN ('register', 'kitchen', 'display')),
  name       text NOT NULL,
  code_hash  bytea NOT NULL UNIQUE,  -- 使い終わった・期限切れのコードは消すので、有効なコードは重ならない
  created_by uuid REFERENCES person (id) ON DELETE SET NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE pos_device_pairing;
DROP TABLE pos_device;
