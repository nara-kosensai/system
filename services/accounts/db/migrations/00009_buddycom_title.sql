-- Buddycom の利用の許可の写しに役職（SAML の title 属性）を足す（08-FR-4-2・10-FR-58。2026-12-22 の決定）。
-- HR が送る値。空なら属性を出さない。既存の行は空（HR が次に送るときに埋まる）。HR→accounts の PUT は title を省けるので、旧い HR とも動く。
-- +goose Up
ALTER TABLE buddycom_entitlement ADD COLUMN title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 200);

-- +goose Down
ALTER TABLE buddycom_entitlement DROP COLUMN title;
