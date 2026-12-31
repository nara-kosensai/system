-- 融通の依頼（計画書「予算の管理」）。部長が、ほかの部署から融通してほしいと頼む。会計の担当が受けるか断る。
-- 受けたときは、同じ金額の融通を予算の動きに記録する（依頼は消さず、決めた結果を残す）。
-- +goose Up
CREATE TABLE accounting_transfer_request (
  id             uuid PRIMARY KEY,
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  source         text NOT NULL CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid')),
  from_dept      uuid NOT NULL REFERENCES department (id),
  to_dept        uuid NOT NULL REFERENCES department (id),
  amount_yen     bigint NOT NULL CHECK (amount_yen > 0),
  reason         text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
  status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'declined')),
  requested_by   uuid NOT NULL REFERENCES person (id),
  decided_by     uuid REFERENCES person (id),
  decided_at     timestamptz,
  created_at     timestamptz NOT NULL,
  CHECK (from_dept <> to_dept),
  CHECK ((status = 'open') = (decided_by IS NULL))
);
ALTER TABLE accounting_transfer_request ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_transfer_request_bypass ON accounting_transfer_request USING (app_bypass());

-- +goose Down
DROP TABLE accounting_transfer_request;
