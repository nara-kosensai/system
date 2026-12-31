-- 出力（SPEC-13 13-FR-20・23・24）。出展者リストと書類の ZIP を、待ち行列で一件ずつ作る。
-- 中身（data）は file_blob と同じく DB に持つ。依頼した人だけが、24時間のあいだ取り出せる。7日で行を消す。
-- +goose Up
CREATE TABLE export_file (
  id            uuid PRIMARY KEY,
  bulk_job_id   uuid REFERENCES bulk_job (id) ON DELETE CASCADE,
  person_id     uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  kind          text NOT NULL,
  params        jsonb NOT NULL,
  state         text NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed')),
  error         text NOT NULL DEFAULT '',
  name          text NOT NULL DEFAULT '',
  content_type  text NOT NULL DEFAULT '',
  data          bytea,
  sensitive     boolean NOT NULL DEFAULT false,
  created_at    timestamptz NOT NULL,
  finished_at   timestamptz,
  expires_at    timestamptz NOT NULL,
  downloaded_at timestamptz
);
CREATE INDEX export_file_queue_idx ON export_file (created_at) WHERE state = 'queued';

-- +goose Down
DROP TABLE export_file;
