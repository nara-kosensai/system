-- Buddycom は KOS からパスワードを配るだけにする（2026-12-28 の決定）。
-- KOS は Buddycom の ID・割り当て・許可・充当・枠・グループ・階層・一括登録の CSV を作らない。
-- Buddycom 側で作った CSV を取り込み、本人にパスワードを配るだけ。
-- KOS にログインできるかは、ユーザー（users の activated_at）で一括管理する。執行部・放送部の所属は、ユーザーの画面で付ける。
-- 表は消さない（データは残す。使わなくなるだけ）。

-- +goose Up

-- 人に利用者（users）の行がなければ作る（執行部・放送部の所属を足すとき）。
-- 同じメールの利用者がいれば何もしない。作った行は、同期のトリガー（sync_person_from_users。00083）が person の legacy_id に結ぶ。
-- トリガーが person を上書きするので、写す値は person と同じにする。activated_at は NULL のままでよい（有効にしない）。
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ensure_user_for_person(p uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  per person%ROWTYPE;
  sn  text;
BEGIN
  SELECT * INTO per FROM person WHERE id = p;
  IF NOT FOUND OR per.legacy_id IS NOT NULL THEN
    RETURN;
  END IF;
  IF EXISTS (SELECT 1 FROM users WHERE lower(email) = per.email) THEN
    RETURN;
  END IF;
  -- 学籍番号は 00001 と同じ取り方。ほかの利用者が使っていれば空のままにする
  sn := substring(per.email from '^[A-Za-z]+([0-9]+)@nara\.kosen-ac\.jp$');
  IF sn IS NOT NULL AND EXISTS (SELECT 1 FROM users WHERE student_no = sn) THEN
    sn := NULL;
  END IF;
  INSERT INTO users (email, name, is_admin, admin_since, activated_at, first_login_confirmed_at, student_no)
  VALUES (per.email, per.display_name, per.is_admin, per.admin_since, per.activated_at, now(), sn);
END $$;
-- +goose StatementEnd

-- 執行部・放送部の所属がある人は、利用者の行を持つ（KOS にログインできるようにするため）
-- +goose StatementBegin
DO $$
DECLARE
  r record;
BEGIN
  FOR r IN SELECT DISTINCT person_id FROM license_group_member LOOP
    PERFORM ensure_user_for_person(r.person_id);
  END LOOP;
END $$;
-- +goose StatementEnd

-- 使わなくなった表（データは残す）
COMMENT ON TABLE buddycom_identity IS '2026-12-28 から使わない（Buddycom の ID の管理は KOS から外した。データは残す）';
COMMENT ON TABLE buddycom_grant IS '2026-12-28 から使わない（Buddycom の割り当て・許可は KOS から外した。データは残す）';
COMMENT ON TABLE buddycom_license_applied IS '2026-12-28 から使わない（組の差分は KOS から外した。データは残す）';
COMMENT ON TABLE buddycom_license_batch IS '2026-12-28 から使わない（組の差分は KOS から外した。データは残す）';
COMMENT ON TABLE buddycom_groups IS '2026-12-28 から使わない（Buddycom のグループは KOS から外した。データは残す）';
COMMENT ON TABLE license_plan IS '2026-12-28 から使わない（ライセンスの枠は KOS から外した。データは残す）';
COMMENT ON TABLE license_allocation IS '2026-12-28 から使わない（ライセンスの配分は KOS から外した。データは残す）';
COMMENT ON TABLE license_group_admin IS '2026-12-28 から使わない（組の担当者は KOS から外した。データは残す）';

-- +goose Down
-- 作った利用者の行は消さない（ログインできる人が変わるため）。関数だけ消す。
DROP FUNCTION ensure_user_for_person(uuid);
