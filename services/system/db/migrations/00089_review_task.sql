-- 審査の「やること」の対応表（SPEC-11 11-FR-30）。段が始まったとき、その段の担当の受信箱に一件ずつ作る。
-- 同じ改訂・同じ段・同じ人では一件だけ（主キーが鍵）。受信箱の項目と対応させ、判断や段の終わりで完了にする。
-- +goose Up
CREATE TABLE review_task (
  revision_id    uuid NOT NULL REFERENCES revision (id) ON DELETE CASCADE,
  stage_position integer NOT NULL CHECK (stage_position >= 1),
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  submission_id  uuid NOT NULL REFERENCES submission (id) ON DELETE CASCADE,
  item_id        uuid NOT NULL REFERENCES inbox_item (id) ON DELETE CASCADE,
  created_at     timestamptz NOT NULL,
  PRIMARY KEY (revision_id, stage_position, person_id)
);
CREATE INDEX review_task_submission_idx ON review_task (submission_id);

-- +goose Down
DROP TABLE review_task;
