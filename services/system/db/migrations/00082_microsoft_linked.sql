-- 学校の Microsoft の連携（10-FR-73 の学生の確認）。Kosensai ID（accounts）が持つ連携の有無の写し。
-- ログイン（RP のコールバック）と account.updated で入れる。提供元の名前だけを見る（外部の ID は HR に来ない）。
-- +goose Up
ALTER TABLE person ADD COLUMN microsoft_linked boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE person DROP COLUMN microsoft_linked;
