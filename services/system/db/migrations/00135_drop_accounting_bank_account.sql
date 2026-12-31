-- 立て替えた人の振込先（口座）は、このシステムで管理しない（2026-12-30 の決定）。00127 の表を消す。
-- +goose Up
DROP TABLE accounting_bank_account;

-- +goose Down
CREATE TABLE accounting_bank_account (
  person_id   uuid PRIMARY KEY REFERENCES person (id) ON DELETE CASCADE,
  -- 銀行・支店・口座の種類・口座番号・名義を JSON にして封じたもの
  account_enc bytea NOT NULL,
  updated_by  uuid NOT NULL REFERENCES person (id),
  updated_at  timestamptz NOT NULL
);
ALTER TABLE accounting_bank_account ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_bank_account_bypass ON accounting_bank_account USING (app_bypass());
