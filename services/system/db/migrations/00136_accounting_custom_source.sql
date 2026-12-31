-- 任意の名前の財源（協賛など）を予算に作れるようにする。財源の id は other_ と 32 桁の16進数。
-- 既定の3つ（委員会費・予備費・後援会援助金）は name が NULL。任意の財源は name を持ち、年度の中で名前が重ならない。
-- 財源の CHECK（3表）は、既定の3つか other_ の形のどちらか。
-- +goose Up
ALTER TABLE accounting_source ADD COLUMN name text;
ALTER TABLE accounting_source ADD CONSTRAINT accounting_source_name_check CHECK (
  (source IN ('committee_fee', 'reserve', 'sponsor_aid') AND name IS NULL) OR
  (source ~ '^other_[0-9a-f]{32}$' AND name IS NOT NULL AND char_length(btrim(name)) BETWEEN 1 AND 50)
);
CREATE UNIQUE INDEX accounting_source_name_key ON accounting_source (fiscal_year_id, name) WHERE name IS NOT NULL;

ALTER TABLE accounting_source DROP CONSTRAINT accounting_source_source_check;
ALTER TABLE accounting_source ADD CONSTRAINT accounting_source_source_check CHECK (
  source IN ('committee_fee', 'reserve', 'sponsor_aid') OR source ~ '^other_[0-9a-f]{32}$'
);
ALTER TABLE accounting_transfer_request DROP CONSTRAINT accounting_transfer_request_source_check;
ALTER TABLE accounting_transfer_request ADD CONSTRAINT accounting_transfer_request_source_check CHECK (
  source IN ('committee_fee', 'reserve', 'sponsor_aid') OR source ~ '^other_[0-9a-f]{32}$'
);
ALTER TABLE accounting_receipt DROP CONSTRAINT accounting_receipt_source_check;
ALTER TABLE accounting_receipt ADD CONSTRAINT accounting_receipt_source_check CHECK (
  source IN ('committee_fee', 'reserve', 'sponsor_aid') OR source ~ '^other_[0-9a-f]{32}$'
);

-- +goose Down
-- 任意の財源の行が残っていれば、元の CHECK が通らず失敗する（データは消さない）
ALTER TABLE accounting_receipt DROP CONSTRAINT accounting_receipt_source_check;
ALTER TABLE accounting_receipt ADD CONSTRAINT accounting_receipt_source_check CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid'));
ALTER TABLE accounting_transfer_request DROP CONSTRAINT accounting_transfer_request_source_check;
ALTER TABLE accounting_transfer_request ADD CONSTRAINT accounting_transfer_request_source_check CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid'));
ALTER TABLE accounting_source DROP CONSTRAINT accounting_source_source_check;
ALTER TABLE accounting_source ADD CONSTRAINT accounting_source_source_check CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid'));
ALTER TABLE accounting_source DROP CONSTRAINT accounting_source_name_check;
DROP INDEX accounting_source_name_key;
ALTER TABLE accounting_source DROP COLUMN name;
