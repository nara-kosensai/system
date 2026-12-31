-- 審査プロセスの期限超過の通知の記録（SPEC-12 12-FR-21）。同じ段の超過は一度だけ送る。
-- +goose Up
CREATE TABLE inbox_stage_alert_sent (
  submission_id uuid NOT NULL,
  stage_position integer NOT NULL,
  person_id     uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  sent_at       timestamptz NOT NULL,
  PRIMARY KEY (submission_id, stage_position, person_id)
);

-- +goose Down
DROP TABLE inbox_stage_alert_sent;
