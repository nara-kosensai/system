-- 参加への招待（SPEC-10 10-FR-50）: 招待を受けた人は、その参加の役割で所属になる。
-- +goose Up
ALTER TABLE invitation ADD COLUMN participation_id uuid;
ALTER TABLE invitation ADD COLUMN role text;
ALTER TABLE invitation ADD CONSTRAINT invitation_target_check CHECK ((participation_id IS NULL) = (role IS NULL));

-- +goose Down
ALTER TABLE invitation DROP CONSTRAINT invitation_target_check;
ALTER TABLE invitation DROP COLUMN role;
ALTER TABLE invitation DROP COLUMN participation_id;
