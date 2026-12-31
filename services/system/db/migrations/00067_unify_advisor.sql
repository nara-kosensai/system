-- 担当教員の表を一つにする（SPEC-10 10-FR-21・45、SPEC-11 11-FR-33）。participation_teacher の内容を participation_advisor へ移し、元の表を消す。
-- +goose Up
INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id)
SELECT t.participation_id, t.person_id, p.fiscal_year_id
FROM participation_teacher t JOIN participation p ON p.id = t.participation_id
ON CONFLICT DO NOTHING;

DROP TABLE participation_teacher;

-- +goose Down
CREATE TABLE participation_teacher (
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  PRIMARY KEY (participation_id, person_id)
);
