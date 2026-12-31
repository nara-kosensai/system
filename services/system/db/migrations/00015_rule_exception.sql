-- 管理者が個別に認めたルールの例外（SPEC-10 10-FR-49）。理由と認めた人を残す。
-- +goose Up
CREATE TABLE rule_exception (
  participation_id  uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  rule              text NOT NULL,
  reason            text NOT NULL,
  granted_by        uuid NOT NULL REFERENCES person (id),
  granted_at        timestamptz NOT NULL,
  PRIMARY KEY (participation_id, rule)
);

-- +goose Down
DROP TABLE rule_exception;
