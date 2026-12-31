-- 審査（SPEC-11 11-FR-30〜33）。改訂に対する段ごとの判断。判断は書いたあと変えない。
-- +goose Up
CREATE TABLE review (
  id           uuid PRIMARY KEY,
  revision_id  uuid NOT NULL REFERENCES revision (id) ON DELETE CASCADE,
  stage_ord    integer NOT NULL CHECK (stage_ord >= 1),
  reviewer_id  uuid NOT NULL REFERENCES person (id),
  decision     text NOT NULL CHECK (decision IN ('approve', 'return', 'reject', 'revoke')),
  reason       text NOT NULL DEFAULT '',
  at           timestamptz NOT NULL
);
CREATE INDEX review_revision_stage_idx ON review (revision_id, stage_ord);

-- +goose Down
DROP TABLE review;
