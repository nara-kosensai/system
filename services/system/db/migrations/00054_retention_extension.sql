-- 保存期限の延長（SPEC-19 19-FR-62）。理由をつけて申請し、申請した人と別の管理者が承認して初めて延びる。
-- +goose Up
CREATE TABLE retention_extension (
  id             uuid PRIMARY KEY,
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  until_date     date NOT NULL,
  reason         text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
  status         text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
  requested_by   uuid NOT NULL REFERENCES person (id),
  requested_at   timestamptz NOT NULL,
  approved_by    uuid REFERENCES person (id),
  decided_at     timestamptz,
  CHECK (approved_by IS NULL OR approved_by <> requested_by)
);
CREATE INDEX retention_extension_pending_idx ON retention_extension (requested_at) WHERE status = 'pending';

-- +goose Down
DROP TABLE retention_extension;
