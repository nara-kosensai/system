-- 立て替えた人の振込先（口座）。口座番号は個人情報なので、暗号化して持つ（用途 sensitive の主鍵で封じる）。
-- 見られるのは本人と会計の担当・管理者だけ。ログや操作の記録には番号を出さない。
-- +goose Up
CREATE TABLE accounting_bank_account (
  person_id   uuid PRIMARY KEY REFERENCES person (id) ON DELETE CASCADE,
  -- 銀行・支店・口座の種類・口座番号・名義を JSON にして封じたもの
  account_enc bytea NOT NULL,
  updated_by  uuid NOT NULL REFERENCES person (id),
  updated_at  timestamptz NOT NULL
);
ALTER TABLE accounting_bank_account ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_bank_account_bypass ON accounting_bank_account USING (app_bypass());

-- +goose Down
DROP TABLE accounting_bank_account;
