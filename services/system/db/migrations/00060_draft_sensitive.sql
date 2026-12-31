-- +goose Up
-- 下書きの要配慮の項目を sensitive 鍵で封じて置く（SPEC-11 11-FR-60）。draft には外した後の値を置く。
ALTER TABLE submission ADD COLUMN draft_sensitive bytea;

-- +goose Down
ALTER TABLE submission DROP COLUMN draft_sensitive;
