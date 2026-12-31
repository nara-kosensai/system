-- 行レベルセキュリティ（SPEC-09 09-FR-20〜23）。団体のデータ（提出・改訂・添付・所属）を、主体ごとに見える範囲へ絞る。
-- 強制は段階的に入れる。既定の接続（DB_APP_ROLE を設定しない）は今まで通り、この RLS を迂回する。
-- hr_app（NOLOGIN の役割）に SET ROLE して初めて、ポリシーが効く。
-- 関数はテーブルの所有者（マイグレーションの役割）として動くので、ポリシーの中で再帰せずに参照できる。
-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  -- 役割はクラスタ全体で一つ。同時に作ると重複で失敗するので、どちらの例外も無視する
  BEGIN
    CREATE ROLE hr_app NOLOGIN;
  EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
  END;
END $$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO hr_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO hr_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO hr_app;
-- 以後に作る表・系列にも同じ権限を与える（audit_event の更新・削除は、表の権限があってもトリガーが拒む）
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO hr_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO hr_app;

-- 主体（app.person_id）。設定がなければ NULL
CREATE FUNCTION app_person() RETURNS uuid LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT NULLIF(current_setting('app.person_id', true), '')::uuid
$$;

-- 管理者とシステムの仕事（app.worker = on）は、すべて見える
CREATE FUNCTION app_bypass() RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT coalesce(current_setting('app.is_admin', true), '') = 'true'
      OR coalesce(current_setting('app.worker', true), '') = 'on'
$$;

-- スタッフ（年度の所管や役割表に載っている）。終わった年度（archived）は数えない
CREATE FUNCTION app_is_staff() RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM staff_assignment sa JOIN fiscal_year fy ON fy.id = sa.fiscal_year_id
                 WHERE sa.person_id = app_person() AND fy.status <> 'archived')
      OR EXISTS (SELECT 1 FROM role_assignment ra JOIN fiscal_year fy ON fy.id = ra.fiscal_year_id
                 WHERE ra.person_id = app_person() AND fy.status <> 'archived')
$$;

-- 参加の所属メンバーか、担当教員（参加の担当）
CREATE FUNCTION app_in_participation(p uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p AND m.person_id = app_person())
      OR EXISTS (SELECT 1 FROM participation_advisor a WHERE a.participation_id = p AND a.person_id = app_person())
$$;

ALTER TABLE submission ENABLE ROW LEVEL SECURITY;
ALTER TABLE submission FORCE ROW LEVEL SECURITY;
CREATE POLICY submission_visible ON submission FOR ALL
  USING (app_bypass() OR app_is_staff() OR app_in_participation(participation_id) OR respondent_person_id = app_person())
  WITH CHECK (app_bypass() OR app_is_staff() OR app_in_participation(participation_id) OR respondent_person_id = app_person());

ALTER TABLE revision ENABLE ROW LEVEL SECURITY;
ALTER TABLE revision FORCE ROW LEVEL SECURITY;
CREATE POLICY revision_visible ON revision FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM submission s WHERE s.id = revision.submission_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM submission s WHERE s.id = revision.submission_id));

ALTER TABLE membership ENABLE ROW LEVEL SECURITY;
ALTER TABLE membership FORCE ROW LEVEL SECURITY;
CREATE POLICY membership_visible ON membership FOR ALL
  USING (app_bypass() OR app_is_staff() OR person_id = app_person() OR app_in_participation(participation_id))
  -- 書くときは本人であるだけでは足りない（自分を他の参加に入れられないように）。参加の関係者・スタッフ・管理者・システムだけ
  WITH CHECK (app_bypass() OR app_is_staff() OR app_in_participation(participation_id));

-- 添付は持ち主と、見える提出・改訂から参照されているもの
ALTER TABLE file_object ENABLE ROW LEVEL SECURITY;
ALTER TABLE file_object FORCE ROW LEVEL SECURITY;
CREATE POLICY file_object_visible ON file_object FOR ALL
  USING (app_bypass() OR app_is_staff() OR owner_id = app_person()
         OR EXISTS (SELECT 1 FROM submission s WHERE s.draft_file_ids ? file_object.id::text)
         OR EXISTS (SELECT 1 FROM revision r WHERE r.file_ids ? file_object.id::text))
  WITH CHECK (app_bypass() OR app_is_staff() OR owner_id = app_person()
         OR EXISTS (SELECT 1 FROM submission s WHERE s.draft_file_ids ? file_object.id::text)
         OR EXISTS (SELECT 1 FROM revision r WHERE r.file_ids ? file_object.id::text));

ALTER TABLE file_blob ENABLE ROW LEVEL SECURITY;
ALTER TABLE file_blob FORCE ROW LEVEL SECURITY;
CREATE POLICY file_blob_visible ON file_blob FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM file_object f WHERE f.id = file_blob.file_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM file_object f WHERE f.id = file_blob.file_id));

-- +goose Down
DROP POLICY file_blob_visible ON file_blob;
ALTER TABLE file_blob NO FORCE ROW LEVEL SECURITY;
ALTER TABLE file_blob DISABLE ROW LEVEL SECURITY;
DROP POLICY file_object_visible ON file_object;
ALTER TABLE file_object NO FORCE ROW LEVEL SECURITY;
ALTER TABLE file_object DISABLE ROW LEVEL SECURITY;
DROP POLICY membership_visible ON membership;
ALTER TABLE membership NO FORCE ROW LEVEL SECURITY;
ALTER TABLE membership DISABLE ROW LEVEL SECURITY;
DROP POLICY revision_visible ON revision;
ALTER TABLE revision NO FORCE ROW LEVEL SECURITY;
ALTER TABLE revision DISABLE ROW LEVEL SECURITY;
DROP POLICY submission_visible ON submission;
ALTER TABLE submission NO FORCE ROW LEVEL SECURITY;
ALTER TABLE submission DISABLE ROW LEVEL SECURITY;
DROP FUNCTION app_in_participation(uuid);
DROP FUNCTION app_is_staff();
DROP FUNCTION app_bypass();
DROP FUNCTION app_person();
-- 役割（hr_app）は残す。権限を消すと、ほかの DB の接続に影響するため
