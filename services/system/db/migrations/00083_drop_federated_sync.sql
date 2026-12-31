-- 00081 で federated_identity を消したのに、00003 の旧 users・user_identities からの同期のトリガーが
-- まだ参照していたので、旧 Hono の Microsoft の結び付け・メールの変更が失敗していた。
-- Microsoft の結び付けは Kosensai ID（accounts）が持つので、user_identities の同期をやめ、
-- users の同期からも federated_identity の行を外す（KOSENSAI_ID_PLAN.md §5）。

-- +goose Up
DROP TRIGGER IF EXISTS user_identities_sync_insert ON user_identities;
DROP TRIGGER IF EXISTS user_identities_sync_delete ON user_identities;
DROP FUNCTION IF EXISTS sync_identity_insert();
DROP FUNCTION IF EXISTS sync_identity_delete();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION sync_person_from_users() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    INSERT INTO person (id, legacy_id, email, display_name, affiliation, is_admin, admin_since, activated_at)
    VALUES (gen_random_uuid(), NEW.id, lower(NEW.email), NEW.name, affiliation_of(NEW.email), NEW.is_admin, NEW.admin_since, NEW.activated_at)
    ON CONFLICT (email) DO UPDATE SET legacy_id = EXCLUDED.legacy_id, display_name = EXCLUDED.display_name,
      is_admin = EXCLUDED.is_admin, admin_since = EXCLUDED.admin_since, activated_at = EXCLUDED.activated_at, updated_at = now();
  ELSE
    UPDATE person SET email = lower(NEW.email), display_name = NEW.name, affiliation = affiliation_of(NEW.email),
      is_admin = NEW.is_admin, admin_since = NEW.admin_since, activated_at = NEW.activated_at,
      version = version + 1, updated_at = now()
    WHERE legacy_id = NEW.id;
    -- 管理者でなくなったら、セッションを作り直させる（権限の変更。03-FR-52）
    IF OLD.is_admin AND NOT NEW.is_admin THEN
      UPDATE session s SET revoked_at = now() FROM person p
      WHERE s.person_id = p.id AND p.legacy_id = NEW.id AND s.revoked_at IS NULL;
    END IF;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- 元の federated_identity は 00081 で消えているので、戻すものは無い（何もしない）
SELECT 1;
