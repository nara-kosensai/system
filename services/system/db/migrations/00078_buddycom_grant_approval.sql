-- Buddycom の利用の許可（SPEC-08 08-FR-26）。SAML で応答を返すのは、管理者が許可した割り当てだけ。
-- 学籍番号による自動の割り当ては、ID の持ち主を決めるだけで、許可ではない（ライセンスの消費を防ぐため）。
-- +goose Up
ALTER TABLE buddycom_grant
  ADD COLUMN approved_at timestamptz,
  ADD COLUMN approved_by uuid REFERENCES person (id),
  ADD CONSTRAINT buddycom_grant_approval_key CHECK ((approved_at IS NULL) = (approved_by IS NULL));

-- 既存の手動の割り当ては、作った管理者が許可したものとして扱う。自動の割り当ては未承認のまま。
UPDATE buddycom_grant SET approved_at = granted_at, approved_by = granted_by WHERE granted_by IS NOT NULL;

-- +goose Down
ALTER TABLE buddycom_grant
  DROP CONSTRAINT buddycom_grant_approval_key,
  DROP COLUMN approved_by,
  DROP COLUMN approved_at;
