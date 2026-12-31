-- 提出の振込日（任意）。提出の期限は振込日の14日前（画面で出す）。
-- +goose Up
ALTER TABLE accounting_submission ADD COLUMN pay_on date;

-- +goose Down
ALTER TABLE accounting_submission DROP COLUMN pay_on;
