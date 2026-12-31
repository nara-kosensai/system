-- 書類とアンケートを一つの機能にする（SPEC-11 11-FR-70）。種類（kind）をなくし、違いは設定（必須・審査プロセス・回答の単位）だけにする。
-- +goose Up
ALTER TABLE requirement DROP COLUMN kind;

-- +goose Down
-- 元の種類は残っていないので、審査プロセスのないものをアンケート、あるものを書類にする
ALTER TABLE requirement ADD COLUMN kind text NOT NULL DEFAULT 'document' CHECK (kind IN ('document', 'survey'));
UPDATE requirement r SET kind = 'survey' WHERE NOT EXISTS (SELECT 1 FROM review_stage s WHERE s.requirement_id = r.id);
ALTER TABLE requirement ALTER COLUMN kind DROP DEFAULT;
