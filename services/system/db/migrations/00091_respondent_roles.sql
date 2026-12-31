-- 構成員ごとのアンケートの対象の役割（SPEC-11 11-FR-72）。NULL なら対象の参加の構成員全員。例: 出演者全員（performer）。
-- +goose Up
ALTER TABLE requirement ADD COLUMN respondent_roles text[];

-- +goose Down
ALTER TABLE requirement DROP COLUMN respondent_roles;
