-- 一括操作のジョブ（SPEC-13 13-FR-14）。一括承認は1件ずつの判断を別に残し、ジョブには件数と内訳を残す。
-- +goose Up
CREATE TABLE bulk_job (
  id           uuid PRIMARY KEY,
  kind         text NOT NULL,
  params       jsonb NOT NULL,
  requested_by uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  state        text NOT NULL CHECK (state IN ('running', 'done', 'failed')),
  result       jsonb,
  created_at   timestamptz NOT NULL DEFAULT now(),
  finished_at  timestamptz
);

-- +goose Down
DROP TABLE bulk_job;
