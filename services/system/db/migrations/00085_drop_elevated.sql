-- 権限が上の印（elevated）を取りやめる（決定 2026-12-22）。2つ目の確認は、管理者にも一般の人にも任意になった。
-- 00084 の印の仕組み（人・代表者の変化をトリガーで outbox に書き、Kosensai ID へ送る）を外す。
-- 00084 は適用済みの環境があるので編集せず、ここで外す。招待のリンク・登録チケットなどは 00084 のまま残す。

-- +goose Up
DROP TRIGGER IF EXISTS membership_elevated_outbox ON membership;
DROP TRIGGER IF EXISTS person_elevated_outbox ON person;
DROP FUNCTION IF EXISTS publish_elevated_membership();
DROP FUNCTION IF EXISTS publish_elevated_person();

-- 送っていない印の変化は、送る先（購読者）がもうない。送らずに済んだものとして閉じる（履歴の行は残す）
UPDATE outbox_events SET dispatched_at = now()
  WHERE topic = 'authz.elevated.changed' AND dispatched_at IS NULL;

-- +goose Down
-- 印の仕組みを戻す（00084 と同じ定義）。戻したあとに送り直すには、コード（購読者・同期）も戻すこと
-- +goose StatementBegin
CREATE FUNCTION publish_elevated_person() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (TG_OP = 'INSERT' AND NEW.is_admin)
     OR (TG_OP = 'UPDATE' AND NEW.is_admin IS DISTINCT FROM OLD.is_admin) THEN
    INSERT INTO outbox_events (id, topic, aggregate_id, payload)
    VALUES (gen_random_uuid(), 'authz.elevated.changed', NEW.id, jsonb_build_object('personId', NEW.id));
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION publish_elevated_membership() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') AND NEW.role = 'representative'
     AND (TG_OP = 'INSERT' OR OLD.role IS DISTINCT FROM NEW.role OR OLD.person_id IS DISTINCT FROM NEW.person_id) THEN
    INSERT INTO outbox_events (id, topic, aggregate_id, payload)
    VALUES (gen_random_uuid(), 'authz.elevated.changed', NEW.person_id, jsonb_build_object('personId', NEW.person_id));
  END IF;
  IF TG_OP IN ('DELETE', 'UPDATE') AND OLD.role = 'representative'
     AND (TG_OP = 'DELETE' OR OLD.role IS DISTINCT FROM NEW.role OR OLD.person_id IS DISTINCT FROM NEW.person_id) THEN
    INSERT INTO outbox_events (id, topic, aggregate_id, payload)
    VALUES (gen_random_uuid(), 'authz.elevated.changed', OLD.person_id, jsonb_build_object('personId', OLD.person_id));
  END IF;
  RETURN coalesce(NEW, OLD);
END $$;
-- +goose StatementEnd

CREATE TRIGGER person_elevated_outbox AFTER INSERT OR UPDATE OF is_admin ON person
  FOR EACH ROW EXECUTE FUNCTION publish_elevated_person();
CREATE TRIGGER membership_elevated_outbox AFTER INSERT OR UPDATE OF role, person_id OR DELETE ON membership
  FOR EACH ROW EXECUTE FUNCTION publish_elevated_membership();
