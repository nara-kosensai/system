-- 会計の担当（計画書「使う人と画面」）。年度ごとに管理者が決める。
-- 役割表（role_assignment）は審査の段の役割に使っているので載せない。部長・委員長は staff_assignment の役職で決める。
-- +goose Up
CREATE TABLE accounting_staff (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (fiscal_year_id, person_id)
);
ALTER TABLE accounting_staff ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_staff_bypass ON accounting_staff USING (app_bypass());

-- +goose Down
DROP TABLE accounting_staff;
