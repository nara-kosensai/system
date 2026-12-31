-- +goose Up
-- 要配慮の項目は改訂の本文（data）から外し、sensitive 鍵で封じた値をここに入れる（SPEC-11 11-FR-60）。
ALTER TABLE revision ADD COLUMN sensitive bytea;

-- +goose Down
ALTER TABLE revision DROP COLUMN sensitive;
