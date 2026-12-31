-- 自動割り当ての結果を、適用するまで案として残す（SPEC-22 22-FR-31・72）。
-- proposal は、作ったときの部門の版と、増える・なくなる人 × 枠。closed_at は、適用か破棄をした日時（入っていれば、もう使えない）。

-- +goose Up
ALTER TABLE assignment_runs
  ADD COLUMN proposal  jsonb,
  ADD COLUMN closed_at timestamptz;

-- +goose Down
ALTER TABLE assignment_runs
  DROP COLUMN proposal,
  DROP COLUMN closed_at;
