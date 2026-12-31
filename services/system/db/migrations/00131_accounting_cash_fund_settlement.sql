-- 後援会の現金の精算（部署ごと）。戻す額と戻した日を記録し、記録したあとは変えられない。
-- +goose Up
CREATE TABLE accounting_cash_fund_settlement (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  dept_id        uuid NOT NULL REFERENCES department (id),
  returned_yen   bigint NOT NULL CHECK (returned_yen >= 0),
  returned_on    date NOT NULL,
  settled_by     uuid NOT NULL REFERENCES person (id),
  settled_at     timestamptz NOT NULL,
  PRIMARY KEY (fiscal_year_id, dept_id)
);
ALTER TABLE accounting_cash_fund_settlement ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_cash_fund_settlement_bypass ON accounting_cash_fund_settlement USING (app_bypass());

-- +goose Down
DROP TABLE accounting_cash_fund_settlement;
