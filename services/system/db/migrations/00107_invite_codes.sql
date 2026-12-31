-- 招待URL（/join/{token}）を招待コードに替える（SPEC-10 10-FR-51）。参加コードは6文字にする（10-FR-73）。
-- (1) 人が招待コードか参加コードを使った時刻（最初の一回）。一度も使っていない人の一括削除（10-FR-54）で見る。
--     招待のリンクの行は組の名簿のリセットで消えるので、人の行に持つ。
-- (2) 配った招待URLは使えなくする。招待コードの行は、同じ表（invite_link。token_hash はコードの SHA-256）に入る。
-- (3) 参加コードは短いので、同じコードが二つの参加に付かないようにする。

-- +goose Up
-- invite_link は行レベルセキュリティを強制しているので、システムの仕事として読み書きする（この取引の中だけ）
SELECT set_config('app.worker', 'on', true);

ALTER TABLE person ADD COLUMN invite_code_used_at timestamptz;
COMMENT ON COLUMN person.invite_code_used_at IS '招待コードか参加コードを最初に使った時刻（以前の招待URL・招待メールも含む）。NULL は一度も使っていない';
UPDATE person p SET invite_code_used_at = u.at FROM (
  SELECT person_id, min(at) AS at FROM (
    SELECT person_id, used_at AS at FROM invite_link_use
    UNION ALL
    SELECT person_id, requested_at FROM membership_request
    UNION ALL
    SELECT p2.id, i.used_at FROM invitation i JOIN person p2 ON p2.email = i.email
     WHERE i.used_at IS NOT NULL AND i.purpose = 'registration'
  ) x GROUP BY person_id
) u WHERE u.person_id = p.id;

UPDATE invite_link SET revoked_at = now() WHERE revoked_at IS NULL AND expires_at > now();
COMMENT ON COLUMN invite_link.token_hash IS '招待コードの SHA-256（コードそのものは持たない。00107 より前は招待URLのトークン）';

CREATE UNIQUE INDEX participation_code_hash_idx ON participation_code (code_hash);

SELECT set_config('app.worker', '', true);

-- +goose Down
-- 招待URLの取り消しは戻さない（戻すと、配った古い URL が再び使えてしまう）
DROP INDEX participation_code_hash_idx;
ALTER TABLE person DROP COLUMN invite_code_used_at;
