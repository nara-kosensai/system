-- 添付ファイルの保存先（SPEC-11 11-FR-50・54、SPEC-19 19-NFR-21）。
-- storage_backend は中身のある場所（db は今の仮置き、r2 は Cloudflare R2）。storage_key はその中の鍵。
-- 既存の行は DB の中にあるので、鍵は ID にしておく（DB の鍵は ID）。R2 への移行は hr files migrate-to-r2。
-- thumb_key は R2 のサムネイル（画像だけ。なければ空）。deleted_at は削除の印（孤立の掃除の後、30日で R2 の中身を消す）。

-- +goose Up
ALTER TABLE file_object ADD COLUMN storage_backend text NOT NULL DEFAULT 'db' CHECK (storage_backend IN ('db', 'r2'));
ALTER TABLE file_object ADD COLUMN storage_key text NOT NULL DEFAULT '';
ALTER TABLE file_object ADD COLUMN thumb_key text NOT NULL DEFAULT '';
ALTER TABLE file_object ADD COLUMN deleted_at timestamptz;
UPDATE file_object SET storage_key = id::text WHERE storage_key = '';
CREATE INDEX file_object_deleted_at_idx ON file_object (deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX file_object_backend_idx ON file_object (storage_backend, id) WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX file_object_backend_idx;
DROP INDEX file_object_deleted_at_idx;
ALTER TABLE file_object DROP COLUMN deleted_at;
ALTER TABLE file_object DROP COLUMN thumb_key;
ALTER TABLE file_object DROP COLUMN storage_key;
ALTER TABLE file_object DROP COLUMN storage_backend;
