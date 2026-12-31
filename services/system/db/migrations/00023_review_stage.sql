-- 審査プロセス（SPEC-11 11-FR-11）。要件ごとに順番を持つ。
-- +goose Up
CREATE TABLE review_stage (
  requirement_id       uuid NOT NULL REFERENCES requirement (id) ON DELETE CASCADE,
  position             integer NOT NULL CHECK (position >= 1),
  role                 text NOT NULL CHECK (role IN ('department_staff', 'section', 'supervising_teacher', 'officer', 'committee_chair')),
  pass_rule            text NOT NULL CHECK (pass_rule IN ('one', 'all')),
  deadline_business_days integer NOT NULL CHECK (deadline_business_days >= 1),
  PRIMARY KEY (requirement_id, position)
);

-- +goose Down
DROP TABLE review_stage;
