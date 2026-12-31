-- 年度の会期の日付・準備期間・今の年度（SPEC-10 10-FR-01）。今の年度は一つだけ。
-- +goose Up
ALTER TABLE fiscal_year
  ADD COLUMN days date[] NOT NULL DEFAULT '{}',
  ADD COLUMN prep_from date,
  ADD COLUMN is_current boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX fiscal_year_current_key ON fiscal_year (is_current) WHERE is_current;

-- +goose Down
DROP INDEX fiscal_year_current_key;
ALTER TABLE fiscal_year
  DROP COLUMN is_current,
  DROP COLUMN prep_from,
  DROP COLUMN days;
