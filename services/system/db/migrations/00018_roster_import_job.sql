-- 名簿の CSV の取込ジョブ（SPEC-10 10-FR-61）。取込は待ち行列に入り、ワーカーが一件ずつ行う。
-- 待っているあいだだけ CSV の本文を持つ（個人情報のため、終わったら消す）。
-- +goose Up
CREATE TABLE roster_import_job (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organization (id) ON DELETE CASCADE,
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  requested_by    uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  is_admin        boolean NOT NULL,
  csv             text NOT NULL,
  status          text NOT NULL CHECK (status IN ('queued', 'running', 'applied', 'blocked', 'failed')),
  result          jsonb,
  error           text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL,
  finished_at     timestamptz
);
CREATE INDEX roster_import_job_queue_idx ON roster_import_job (created_at) WHERE status = 'queued';

-- +goose Down
DROP TABLE roster_import_job;
