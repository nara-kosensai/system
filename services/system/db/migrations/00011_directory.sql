-- 人・団体・参加の台帳（SPEC-10 §3-1・§3-3・§3-5）。年度をまたぐ団体と、年度ごとの参加・所属。
-- +goose Up
CREATE TABLE fiscal_year (
  id          uuid PRIMARY KEY,
  number      integer NOT NULL UNIQUE,                 -- 第N回
  name        text NOT NULL,
  status      text NOT NULL DEFAULT 'prep' CHECK (status IN ('prep', 'session', 'closed', 'archived')),
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE organization (
  id          uuid PRIMARY KEY,
  name        text NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('class', 'club', 'circle', 'committee', 'department', 'external')),
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- 参加: 団体 × 年度 × 種類。1団体が同じ年度に複数の種類で参加できる（10-FR-22）
CREATE TABLE participation (
  id               uuid PRIMARY KEY,
  organization_id  uuid NOT NULL REFERENCES organization (id) ON DELETE CASCADE,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  kind             text NOT NULL CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods')),
  name             text NOT NULL,                      -- 企画名・店名
  status           text NOT NULL DEFAULT 'applied' CHECK (status IN (
    'applied', 'reviewing', 'rejected', 'confirmed', 'preparing', 'ready',
    'suspended', 'ended', 'settled')),
  status_reason    text,                               -- 不採択・停止の理由（10-FR-32）
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, fiscal_year_id, kind)
);

-- 所属（役割）: 人 × 参加 × 役割（10-FR-40 の「1人1団体」などのルールは、登録のときにアプリで検査する）
CREATE TABLE membership (
  id               uuid PRIMARY KEY,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  role             text NOT NULL CHECK (role IN (
    'representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member')),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (participation_id, person_id, role)
);
CREATE INDEX membership_person_idx ON membership (person_id);

-- +goose Down
DROP TABLE membership;
DROP TABLE participation;
DROP TABLE organization;
DROP TABLE fiscal_year;
