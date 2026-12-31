-- 後援会から先に受け取った現金（部署ごと）。使った額は、後援会の現金で払った領収書から出す。
-- +goose Up
CREATE TABLE accounting_cash_fund_receipt (
  id               uuid PRIMARY KEY,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  dept_id          uuid NOT NULL REFERENCES department (id),
  amount_yen       bigint NOT NULL CHECK (amount_yen > 0),
  received_on      date NOT NULL,
  recorded_by      uuid NOT NULL REFERENCES person (id),
  created_at       timestamptz NOT NULL
);
ALTER TABLE accounting_cash_fund_receipt ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_cash_fund_receipt_bypass ON accounting_cash_fund_receipt USING (app_bypass());

-- +goose Down
DROP TABLE accounting_cash_fund_receipt;
