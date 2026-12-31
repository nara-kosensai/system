-- 二者承認（SPEC-03 03-FR-65・SPEC-10 10-FR-13）: 申請と別の管理者の承認の2段で行う操作の記録
-- +goose Up
CREATE TABLE dual_control_request (
  id           uuid PRIMARY KEY,
  action       text NOT NULL,
  payload      jsonb NOT NULL,
  requested_by uuid NOT NULL REFERENCES person (id),
  requested_at timestamptz NOT NULL,
  approved_by  uuid REFERENCES person (id),
  decided_at   timestamptz,
  status       text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'expired')),
  CHECK (approved_by IS NULL OR approved_by <> requested_by)
);
CREATE INDEX dual_control_request_pending_idx ON dual_control_request (requested_at) WHERE status = 'pending';

-- +goose Down
DROP TABLE dual_control_request;
