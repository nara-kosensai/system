-- 後援会の現金の精算で、使った額が受け取った額を超えたとき（追給）を記録できるようにする。
-- 戻入・追給額は、負なら追給（使った額のほうが多い）。
-- +goose Up
ALTER TABLE accounting_cash_fund_settlement DROP CONSTRAINT IF EXISTS accounting_cash_fund_settlement_returned_yen_check;

-- +goose Down
UPDATE accounting_cash_fund_settlement SET returned_yen = 0 WHERE returned_yen < 0;
ALTER TABLE accounting_cash_fund_settlement ADD CONSTRAINT accounting_cash_fund_settlement_returned_yen_check CHECK (returned_yen >= 0);
