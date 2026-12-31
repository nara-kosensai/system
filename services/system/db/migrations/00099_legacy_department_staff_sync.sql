-- 旧の部門・所属（departments・user_roles。管理の「部門」「ユーザー」の画面が書く）を、
-- 新しい台帳（department・department_edition・staff_assignment。10-FR-02・03）へ写す。
-- 旧の所属は年度を持たないので、写す先は今の年度だけ。前の年度の所属は、そのまま残る。
-- 旧への書き込みは Hono と Go の両方にあるので、00003 の person と同じくトリガーで写す。
-- 部門は部だけを写し、課・班の人も部の所属にする（課・班の責任者は section_head）。
-- +goose Up

-- 利用の許可（Buddycom の部門・役職）の計算し直しを頼む。同じ取引・同じ人では1回だけ書く
-- +goose StatementBegin
CREATE FUNCTION sync_entitlements_changed(p uuid) RETURNS void LANGUAGE sql AS $$
  INSERT INTO outbox_events (id, topic, aggregate_id, payload)
  SELECT gen_random_uuid(), 'buddycom.entitlements.changed', p, jsonb_build_object('personId', p::text)
  WHERE NOT EXISTS (SELECT 1 FROM outbox_events
    WHERE dispatched_at IS NULL AND next_attempt_at = now() AND created_at = now()
      AND topic = 'buddycom.entitlements.changed' AND aggregate_id = p)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION staff_position_of(kind role_kind, unit_id integer) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE WHEN kind <> 'manager' THEN 'member' WHEN unit_id IS NULL THEN 'head' ELSE 'section_head' END
$$;
-- +goose StatementEnd

-- 旧の部門を新しい台帳に入れる（名前の同じ、まだ結び付いていない部があれば結び付ける）
-- +goose StatementBegin
CREATE FUNCTION link_legacy_department(lid integer, lname text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  UPDATE department SET legacy_id = lid::text WHERE id = (
    SELECT id FROM department WHERE legacy_id IS NULL AND parent_id IS NULL AND name = lname ORDER BY id LIMIT 1);
  IF NOT FOUND THEN
    INSERT INTO department (id, name, legacy_id) VALUES (gen_random_uuid(), lname, lid::text);
  END IF;
  INSERT INTO department_edition (department_id, fiscal_year_id, active)
  SELECT d.id, fy.id, true FROM department d, fiscal_year fy WHERE d.legacy_id = lid::text AND fy.is_current
  ON CONFLICT DO NOTHING;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION sync_department_from_departments() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    PERFORM link_legacy_department(NEW.id, NEW.name);
  ELSIF TG_OP = 'UPDATE' THEN
    UPDATE department SET name = NEW.name WHERE legacy_id = NEW.id::text;
  ELSE
    -- 前の年度の所属や団体の所管が指しているので消さず、今の年度で無効にする
    UPDATE department_edition e SET active = false FROM department d, fiscal_year fy
    WHERE d.legacy_id = OLD.id::text AND e.department_id = d.id AND fy.id = e.fiscal_year_id AND fy.is_current;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER departments_sync_department AFTER INSERT OR DELETE OR UPDATE OF name ON departments
  FOR EACH ROW EXECUTE FUNCTION sync_department_from_departments();

-- +goose StatementBegin
CREATE FUNCTION sync_staff_from_user_roles() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE who uuid;
BEGIN
  IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND (OLD.user_id, OLD.department_id) IS DISTINCT FROM (NEW.user_id, NEW.department_id)) THEN
    DELETE FROM staff_assignment sa USING person p, department d, fiscal_year fy
    WHERE p.legacy_id = OLD.user_id AND d.legacy_id = OLD.department_id::text AND fy.is_current
      AND sa.person_id = p.id AND sa.department_id = d.id AND sa.fiscal_year_id = fy.id
    RETURNING sa.person_id INTO who;
    IF who IS NOT NULL THEN PERFORM sync_entitlements_changed(who); END IF;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    who := NULL;
    INSERT INTO staff_assignment AS cur (id, person_id, fiscal_year_id, department_id, position)
    SELECT gen_random_uuid(), p.id, fy.id, d.id, staff_position_of(NEW.kind, NEW.unit_id)
    FROM person p, department d, fiscal_year fy
    WHERE p.legacy_id = NEW.user_id AND d.legacy_id = NEW.department_id::text AND fy.is_current
    ON CONFLICT (person_id, fiscal_year_id, department_id) DO UPDATE SET position = EXCLUDED.position
      WHERE cur.position <> EXCLUDED.position
    RETURNING cur.person_id INTO who;
    IF who IS NOT NULL THEN PERFORM sync_entitlements_changed(who); END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER user_roles_sync_staff AFTER INSERT OR DELETE OR UPDATE OF user_id, department_id, kind, unit_id ON user_roles
  FOR EACH ROW EXECUTE FUNCTION sync_staff_from_user_roles();

-- 年度の所属を、旧の所属に合わせる。旧と結び付いていない部門の所属には触らない
-- +goose StatementBegin
CREATE FUNCTION sync_staff_of_year(fy uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE who uuid;
BEGIN
  INSERT INTO department_edition (department_id, fiscal_year_id, active)
  SELECT d.id, fy, true FROM department d JOIN departments o ON o.id::text = d.legacy_id
  ON CONFLICT DO NOTHING;

  FOR who IN
    DELETE FROM staff_assignment sa USING department d
    WHERE sa.fiscal_year_id = fy AND d.id = sa.department_id AND d.legacy_id IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM user_roles ur JOIN person p ON p.legacy_id = ur.user_id
                      WHERE p.id = sa.person_id AND ur.department_id::text = d.legacy_id)
    RETURNING sa.person_id
  LOOP PERFORM sync_entitlements_changed(who); END LOOP;

  INSERT INTO staff_assignment AS cur (id, person_id, fiscal_year_id, department_id, position)
  SELECT gen_random_uuid(), p.id, fy, d.id, staff_position_of(ur.kind, ur.unit_id)
  FROM user_roles ur JOIN person p ON p.legacy_id = ur.user_id JOIN department d ON d.legacy_id = ur.department_id::text
  ON CONFLICT (person_id, fiscal_year_id, department_id) DO UPDATE SET position = EXCLUDED.position
    WHERE cur.position <> EXCLUDED.position;

  -- 今の年度が変わると、所属が同じ人も属性の元が変わるので、所属のある人すべてを計算し直す
  FOR who IN SELECT DISTINCT person_id FROM staff_assignment WHERE fiscal_year_id = fy
  LOOP PERFORM sync_entitlements_changed(who); END LOOP;
END $$;
-- +goose StatementEnd

-- 今の年度にしたとき。終わった年度に戻したときは、その年度の記録を書き換えない
-- +goose StatementBegin
CREATE FUNCTION sync_staff_on_current_year() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status NOT IN ('closed', 'archived') THEN PERFORM sync_staff_of_year(NEW.id); END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fiscal_year_sync_staff AFTER INSERT OR UPDATE OF is_current ON fiscal_year
  FOR EACH ROW WHEN (NEW.is_current) EXECUTE FUNCTION sync_staff_on_current_year();

-- 今あるものを写す
SELECT link_legacy_department(id, name) FROM departments ORDER BY id;
SELECT sync_staff_of_year(id) FROM fiscal_year WHERE is_current AND status NOT IN ('closed', 'archived');

-- +goose Down
-- 写した部門と所属は残す（団体の所管などが指しているため）
DROP TRIGGER fiscal_year_sync_staff ON fiscal_year;
DROP TRIGGER user_roles_sync_staff ON user_roles;
DROP TRIGGER departments_sync_department ON departments;
DROP FUNCTION sync_staff_on_current_year();
DROP FUNCTION sync_staff_of_year(uuid);
DROP FUNCTION sync_staff_from_user_roles();
DROP FUNCTION sync_department_from_departments();
DROP FUNCTION link_legacy_department(integer, text);
DROP FUNCTION staff_position_of(role_kind, integer);
DROP FUNCTION sync_entitlements_changed(uuid);
