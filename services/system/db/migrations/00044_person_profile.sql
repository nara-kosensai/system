-- 人の検索に使う、かなと学籍番号（SPEC-10 10-FR-10・12）。学籍番号は学生だけ、見せるのは管理者だけ
-- +goose Up
ALTER TABLE person ADD COLUMN kana text;
ALTER TABLE person ADD COLUMN student_no text CHECK (student_no IS NULL OR (student_no <> '' AND affiliation = 'student'));
CREATE UNIQUE INDEX person_student_no_key ON person (student_no) WHERE student_no IS NOT NULL;

-- +goose Down
DROP INDEX person_student_no_key;
ALTER TABLE person DROP COLUMN student_no;
ALTER TABLE person DROP COLUMN kana;
