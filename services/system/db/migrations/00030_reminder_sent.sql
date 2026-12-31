-- 締切の督促の送信の記録（SPEC-12 12-FR-23）。同じ督促は参加ごとに1回だけ送るための記録。
-- +goose Up
CREATE TABLE inbox_reminder_sent (
  requirement_id   uuid NOT NULL REFERENCES requirement (id) ON DELETE CASCADE,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  kind             text NOT NULL CHECK (kind IN ('week_before', 'day_before', 'overdue')),
  sent_at          timestamptz NOT NULL,
  PRIMARY KEY (requirement_id, participation_id, person_id, kind)
);

-- +goose Down
DROP TABLE inbox_reminder_sent;
