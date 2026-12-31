-- 様式の型（SPEC-11 11-FR-01）。form（入力フォーム型。既定）・file（学校指定のファイルを添付）・custom（専用画面。JSON を持つ）。
-- 既存の様式は、雛形のファイル（templateFileId）を持つ版があれば file、なければ form にする。
-- +goose Up
ALTER TABLE form_template ADD COLUMN kind text NOT NULL DEFAULT 'form' CHECK (kind IN ('form', 'file', 'custom'));
UPDATE form_template t SET kind = 'file'
WHERE EXISTS (SELECT 1 FROM form_version v WHERE v.template_id = t.id AND v.schema::text LIKE '%"templateFileId"%');

-- +goose Down
ALTER TABLE form_template DROP COLUMN kind;
