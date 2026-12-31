-- 学年・クラス・学科の年度ごとの値（SPEC-10 10-FR-11）。表示は今の年度の値。
-- +goose Up
CREATE TABLE person_term (
  person_id       uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  grade           smallint CHECK (grade IS NULL OR grade BETWEEN 1 AND 5),
  class_name      text,
  department      text,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (person_id, fiscal_year_id)
);

-- +goose Down
DROP TABLE person_term;
