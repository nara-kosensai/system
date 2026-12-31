-- 審査者だけが書ける項目（SPEC-11 11-FR-34）。審査中に審査者が書いた内容は、判断とともに審査の記録に残す。
-- +goose Up
ALTER TABLE submission ADD COLUMN reviewer_draft jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE review ADD COLUMN reviewer_data jsonb NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE review DROP COLUMN reviewer_data;
ALTER TABLE submission DROP COLUMN reviewer_draft;
