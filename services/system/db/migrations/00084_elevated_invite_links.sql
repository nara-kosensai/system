-- elevated（権限が上の印）の同期と、招待のリンク（属性ごとの招待）。HR との契約（docs/specs/06-oidc-provider.md 2・5）。
--
-- (1) elevated の変化は、変更と同じトランザクションで outbox_events に書く（トリガー）。購読者（accounts.elevated）が
--     その時点の値を計算して Kosensai ID へ PUT する。変化の元は、人の is_admin（旧 users の同期を含む）と、
--     参加の代表者の所属（membership.role = 'representative'。権限の定義は services/system/internal/authz/elevated）。
--     既存の人の印は、このマイグレーションでは送らない。初回は `hr accounts sync-elevated` で全員を送る。
-- (2) 招待のリンク（invite_link）。トークンは持たず、SHA-256 のハッシュだけを持つ。属性（所属・参加と役割）は
--     人ごとの招待と同じ集まり。使用の数は invite_link_use で人ごとに残す（誰が登録したかの監査）。
-- (3) 人ごとの招待（invitation）は廃止する。未使用の招待は、ここで取り消す（リンクにはできないため）。
--     表は履歴として残す（書き込みは止める）。消すのは後の版で、利用が無いことを確かめてから。

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION publish_elevated_person() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- 管理者の印が付いた・外れた人（作られたときに管理者だったものを含む）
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
  -- 代表者の所属が付いた・外れた・移った人（代表者は、参加の所属を決める・招待する権限を持つ）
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

-- 招待のリンク
CREATE TABLE invite_link (
  id               uuid PRIMARY KEY,
  token_hash       bytea NOT NULL UNIQUE,                 -- トークンの SHA-256（トークンそのものは持たない）
  label            text NOT NULL DEFAULT '' CHECK (char_length(label) <= 100),
  affiliation      text NOT NULL CHECK (affiliation IN ('student', 'teacher', 'external')),
  participation_id uuid REFERENCES participation (id) ON DELETE CASCADE,  -- 初めの所属（参加）。なければ所属だけ
  role             text CHECK (role IN ('representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member')),
  created_by       uuid NOT NULL REFERENCES person (id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  expires_at       timestamptz NOT NULL,
  max_uses         integer CHECK (max_uses IS NULL OR max_uses > 0),
  uses             integer NOT NULL DEFAULT 0 CHECK (uses >= 0),
  revoked_at       timestamptz,
  revoked_by       uuid REFERENCES person (id),
  CHECK ((participation_id IS NULL) = (role IS NULL)),
  CHECK (expires_at > created_at),
  CHECK (max_uses IS NULL OR uses <= max_uses)
);
CREATE INDEX invite_link_participation_idx ON invite_link (participation_id) WHERE participation_id IS NOT NULL;

-- 誰が登録したか（人ごとに一度）
CREATE TABLE invite_link_use (
  link_id    uuid NOT NULL REFERENCES invite_link (id) ON DELETE CASCADE,
  person_id  uuid NOT NULL REFERENCES person (id),
  used_at    timestamptz NOT NULL,
  PRIMARY KEY (link_id, person_id)
);
CREATE INDEX invite_link_use_person_idx ON invite_link_use (person_id);

-- RLS（09-FR-20〜23）: 管理者と仕事（システム）は全部。参加の代表者は、自分の参加のリンクだけ。
-- 登録（トークンでの参照）はシステムの接続で行う（tx.WithSystem）ので、ポリシーを通る。
-- +goose StatementBegin
CREATE FUNCTION app_represents(p uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p AND m.person_id = app_person() AND m.role = 'representative')
$$;
-- +goose StatementEnd

ALTER TABLE invite_link ENABLE ROW LEVEL SECURITY;
ALTER TABLE invite_link FORCE ROW LEVEL SECURITY;
CREATE POLICY invite_link_visible ON invite_link FOR ALL
  USING (app_bypass() OR (participation_id IS NOT NULL AND app_represents(participation_id)))
  WITH CHECK (app_bypass() OR (participation_id IS NOT NULL AND app_represents(participation_id)));

ALTER TABLE invite_link_use ENABLE ROW LEVEL SECURITY;
ALTER TABLE invite_link_use FORCE ROW LEVEL SECURITY;
CREATE POLICY invite_link_use_visible ON invite_link_use FOR ALL
  USING (app_bypass() OR EXISTS (SELECT 1 FROM invite_link l WHERE l.id = invite_link_use.link_id))
  WITH CHECK (app_bypass() OR EXISTS (SELECT 1 FROM invite_link l WHERE l.id = invite_link_use.link_id));

-- 人ごとの招待は廃止する。未使用・未取消のものは、ここで取り消す（リンクに替えられないので、もう使えない）
UPDATE invitation SET revoked_at = now() WHERE used_at IS NULL AND revoked_at IS NULL;
COMMENT ON TABLE invitation IS '廃止（00084）。人ごとの招待は招待のリンク（invite_link）に替えた。読むのは履歴だけ';

-- +goose Down
-- 招待の取り消し（revoked_at）は戻さない（戻すと、古い人ごとの招待が再び使えてしまう）。
DROP TABLE invite_link_use;
DROP TABLE invite_link;
DROP FUNCTION app_represents(uuid);
DROP TRIGGER membership_elevated_outbox ON membership;
DROP TRIGGER person_elevated_outbox ON person;
DROP FUNCTION publish_elevated_membership();
DROP FUNCTION publish_elevated_person();
COMMENT ON TABLE invitation IS NULL;
