-- 人の統合（people.merge）は、管理者一人で行える（10-FR-13。2026-12-28 の決定）。
-- 申請した人と承認した人が同じ行を、人の統合だけで許す。ほかの操作（非常時の CSV など）は、これまでどおり別の管理者の承認が要る。
-- +goose Up
ALTER TABLE dual_control_request DROP CONSTRAINT dual_control_request_check;
ALTER TABLE dual_control_request ADD CONSTRAINT dual_control_request_check
  CHECK (approved_by IS NULL OR approved_by <> requested_by OR action = 'people.merge');

-- +goose Down
-- 一人で行った統合の記録が残っていても戻せるように、既にある行は確かめない
ALTER TABLE dual_control_request DROP CONSTRAINT dual_control_request_check;
ALTER TABLE dual_control_request ADD CONSTRAINT dual_control_request_check
  CHECK (approved_by IS NULL OR approved_by <> requested_by) NOT VALID;
