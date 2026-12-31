-- アンケートの回答の単位（SPEC-11 11-FR-72）。participation は参加ごとに1つ（既定）、member は構成員ごとに1つ。
-- +goose Up
ALTER TABLE requirement ADD COLUMN respondent_scope text NOT NULL DEFAULT 'participation' CHECK (respondent_scope IN ('participation', 'member'));

-- +goose Down
ALTER TABLE requirement DROP COLUMN respondent_scope;
