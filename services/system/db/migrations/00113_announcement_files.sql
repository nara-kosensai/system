-- お知らせの添付（SPEC-12 12-FR-36）。2026-12-29 の決定。
-- +goose Up

-- 添付（file_object の id の文字列の配列。inquiry_message の file_ids と同じ形）
ALTER TABLE announcement ADD COLUMN file_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(file_ids) = 'array');
CREATE INDEX announcement_files_idx ON announcement USING gin (file_ids);

-- お知らせが届いた人は、その添付を読める（書く側の条件は広げない。ポリシーは「または」で足される）
CREATE POLICY file_object_announcement_visible ON file_object FOR SELECT
  USING (EXISTS (SELECT 1 FROM announcement a JOIN inbox_item i ON i.announcement_id = a.id
                 WHERE a.file_ids ? file_object.id::text AND i.person_id = app_person()));

-- +goose Down
DROP POLICY file_object_announcement_visible ON file_object;
DROP INDEX announcement_files_idx;
ALTER TABLE announcement DROP COLUMN file_ids;
