-- 個人情報の保存期限（SPEC-19 19-FR-61）。年度の終わり（既定は翌年3月末。年度の設定で決める）を過ぎたら、その年度の個人情報を消す。空なら消さない。
-- +goose Up
ALTER TABLE fiscal_year ADD COLUMN retain_until date;

-- +goose Down
ALTER TABLE fiscal_year DROP COLUMN retain_until;
