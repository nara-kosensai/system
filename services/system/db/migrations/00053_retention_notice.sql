-- 消去の予告（SPEC-19 19-FR-62）。管理者に一度だけ知らせるための記録。
-- +goose Up
CREATE TABLE retention_notice_sent (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  sent_at        timestamptz NOT NULL,
  PRIMARY KEY (fiscal_year_id, person_id)
);

-- +goose Down
DROP TABLE retention_notice_sent;
