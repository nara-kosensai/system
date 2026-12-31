-- アクティベートを個人だけの設定にする。部門の設定は、今のメンバーの個人の設定に移してから消す。
-- 有効かどうかは「個人か、所属する部門のどれかの日時が過ぎている」だったので、いちばん早い日時を個人に入れれば、
-- ログインできる人・できない人と予約の日時は変わらない（person へは users のトリガーで写る）。
-- 新しく登録する人は、アプリが登録の時点で有効にする。

-- +goose Up
UPDATE users u SET activated_at = LEAST(u.activated_at, d.at)
FROM (SELECT r.user_id, min(x.activated_at) AS at
      FROM user_roles r JOIN departments x ON x.id = r.department_id
      WHERE x.activated_at IS NOT NULL GROUP BY r.user_id) d
WHERE d.user_id = u.id AND (u.activated_at IS NULL OR d.at < u.activated_at);
UPDATE departments SET activated_at = NULL WHERE activated_at IS NOT NULL;

-- +goose Down
-- 部門の設定は戻せない（個人の設定に入っているので、ログインできる人は変わらない）
SELECT 1;
