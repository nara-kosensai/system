-- 添付の暗号化（11-FR-55）と PDF の見本（11-FR-52）。
-- encrypted は要配慮の添付（中身を PurposeFiles の鍵で封じた）。見本は作らない。
-- file_preview は docx・xlsx を変換した PDF。中身の権限は file_blob と同じ（file_object が見えれば見える）。

-- +goose Up
ALTER TABLE file_object ADD COLUMN encrypted boolean NOT NULL DEFAULT false;

CREATE TABLE file_preview (
  file_id    uuid PRIMARY KEY REFERENCES file_object (id) ON DELETE CASCADE,
  status     text NOT NULL CHECK (status IN ('queued', 'done', 'failed', 'skipped')),
  data       bytea,
  error      text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL
);

ALTER TABLE file_preview ENABLE ROW LEVEL SECURITY;
ALTER TABLE file_preview FORCE ROW LEVEL SECURITY;
CREATE POLICY file_preview_visible ON file_preview FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM file_object f WHERE f.id = file_preview.file_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM file_object f WHERE f.id = file_preview.file_id));

-- +goose Down
DROP POLICY file_preview_visible ON file_preview;
ALTER TABLE file_preview NO FORCE ROW LEVEL SECURITY;
ALTER TABLE file_preview DISABLE ROW LEVEL SECURITY;
DROP TABLE file_preview;
ALTER TABLE file_object DROP COLUMN encrypted;
