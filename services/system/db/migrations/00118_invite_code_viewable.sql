-- 招待コードを、発行したあとも発行できる人（管理者・その団体の代表者）が見られるようにする（SPEC-10 10-FR-51）。
-- 照合は今までどおり SHA-256（token_hash）で行う。見せるための控えは、暗号化して持つ（crypto.Envelope。用途 sensitive）。
-- これより前に作ったコードには控えがない（ハッシュからは戻せない）。

-- +goose Up
ALTER TABLE invite_link ADD COLUMN code_sealed bytea;
COMMENT ON COLUMN invite_link.token_hash IS '招待コードの SHA-256（照合に使う）';
COMMENT ON COLUMN invite_link.code_sealed IS '招待コードの控え（暗号化）。NULL は、控えのない古いコードか、取り消したコード';

-- +goose Down
ALTER TABLE invite_link DROP COLUMN code_sealed;
