-- 参加の項目（場所・所管部門・顧客コード・種類ごとの追加項目・版）と、年度・種類の追加項目の定義（SPEC-10 10-FR-21）。
-- +goose Up
ALTER TABLE participation
  ADD COLUMN location text,
  ADD COLUMN owner_department_id uuid REFERENCES department (id) ON DELETE SET NULL,
  ADD COLUMN customer_code text,
  ADD COLUMN extra jsonb NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN version integer NOT NULL DEFAULT 1;

CREATE TABLE participation_extra_schema (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods')),
  schema jsonb NOT NULL,
  updated_at timestamptz NOT NULL,
  PRIMARY KEY (fiscal_year_id, kind)
);

-- +goose Down
DROP TABLE participation_extra_schema;

ALTER TABLE participation
  DROP COLUMN version,
  DROP COLUMN extra,
  DROP COLUMN customer_code,
  DROP COLUMN owner_department_id,
  DROP COLUMN location;
