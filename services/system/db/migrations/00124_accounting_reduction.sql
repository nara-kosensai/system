-- +goose Up
-- 割当を減らす（部署から未割当へ戻す）。元の動きは消さず、減らす動きを追記する。
-- 戻し先が未割当のときは to_dept を NULL にする。
ALTER TABLE accounting_budget_movement DROP CONSTRAINT accounting_budget_movement_kind_check;
ALTER TABLE accounting_budget_movement ADD CONSTRAINT accounting_budget_movement_kind_check
  CHECK (kind IN ('allocation', 'transfer', 'reduction'));
ALTER TABLE accounting_budget_movement ALTER COLUMN to_dept DROP NOT NULL;
ALTER TABLE accounting_budget_movement DROP CONSTRAINT accounting_budget_movement_check;
ALTER TABLE accounting_budget_movement ADD CONSTRAINT accounting_budget_movement_shape_check
  CHECK (
    (kind = 'allocation' AND from_dept IS NULL AND to_dept IS NOT NULL) OR
    (kind = 'reduction' AND from_dept IS NOT NULL AND to_dept IS NULL) OR
    (kind = 'transfer' AND from_dept IS NOT NULL AND to_dept IS NOT NULL AND from_dept <> to_dept)
  );

-- +goose Down
ALTER TABLE accounting_budget_movement DROP CONSTRAINT accounting_budget_movement_shape_check;
ALTER TABLE accounting_budget_movement ALTER COLUMN to_dept SET NOT NULL;
ALTER TABLE accounting_budget_movement DROP CONSTRAINT accounting_budget_movement_kind_check;
ALTER TABLE accounting_budget_movement ADD CONSTRAINT accounting_budget_movement_kind_check
  CHECK (kind IN ('allocation', 'transfer'));
ALTER TABLE accounting_budget_movement ADD CONSTRAINT accounting_budget_movement_check
  CHECK (
    (kind = 'allocation' AND from_dept IS NULL) OR
    (kind = 'transfer' AND from_dept IS NOT NULL AND from_dept <> to_dept)
  );
