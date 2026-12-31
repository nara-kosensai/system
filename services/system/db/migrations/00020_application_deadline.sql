-- 応募の締切（SPEC-10 10-FR-33）。年度ごとに持つ。空なら締切はない。
-- +goose Up
ALTER TABLE fiscal_year ADD COLUMN application_deadline timestamptz;

-- +goose Down
ALTER TABLE fiscal_year DROP COLUMN application_deadline;
