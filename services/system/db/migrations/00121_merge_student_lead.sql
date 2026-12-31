-- 「学生責任者」（student_lead）を「代表者」（representative）にまとめる（10-FR-43・53。2026-12-29 の決定）。
-- 同じ人が両方の役割を持つ参加・両方の規則がある年度は、代表者の行だけを残す。
-- 学年の決まり（模擬店の代表者は3年生以上）は、これからの登録で確かめる。今いる人は変えない。
-- +goose Up
DELETE FROM membership l USING membership r
WHERE l.role = 'student_lead' AND r.role = 'representative'
  AND r.participation_id = l.participation_id AND r.person_id = l.person_id;
UPDATE membership SET role = 'representative' WHERE role = 'student_lead';
ALTER TABLE membership DROP CONSTRAINT membership_role_check,
  ADD CONSTRAINT membership_role_check CHECK (role IN (
    'representative', 'cook', 'seller', 'ingredient_manager', 'performer', 'member'));

UPDATE invite_link SET role = 'representative' WHERE role = 'student_lead';
ALTER TABLE invite_link DROP CONSTRAINT invite_link_role_check,
  ADD CONSTRAINT invite_link_role_check CHECK (role IN (
    'representative', 'cook', 'seller', 'ingredient_manager', 'performer', 'member'));

DELETE FROM headcount_rule l USING headcount_rule r
WHERE l.role = 'student_lead' AND r.role = 'representative'
  AND r.fiscal_year_id = l.fiscal_year_id AND r.kind = l.kind;
UPDATE headcount_rule SET role = 'representative' WHERE role = 'student_lead';

-- フォームの提出できる役割・確認する役割（並びは保ち、重なりをなくす）
UPDATE requirement SET submitter_roles = CASE WHEN 'representative' = ANY (submitter_roles)
  THEN array_remove(submitter_roles, 'student_lead')
  ELSE array_replace(submitter_roles, 'student_lead', 'representative') END
WHERE 'student_lead' = ANY (submitter_roles);
UPDATE requirement SET confirm_roles = CASE WHEN 'representative' = ANY (confirm_roles)
  THEN array_remove(confirm_roles, 'student_lead')
  ELSE array_replace(confirm_roles, 'student_lead', 'representative') END
WHERE 'student_lead' = ANY (confirm_roles);
-- 宣誓は役割ごとに一つ。代表者の宣誓があればそれを残し、なければ学生責任者の宣誓を代表者のものにする
UPDATE requirement SET confirm_pledges = (
  SELECT COALESCE(jsonb_agg(CASE WHEN p.v ->> 'role' = 'student_lead'
    THEN jsonb_set(p.v, '{role}', '"representative"') ELSE p.v END ORDER BY p.n), '[]')
  FROM jsonb_array_elements(confirm_pledges) WITH ORDINALITY AS p (v, n)
  WHERE p.v ->> 'role' <> 'student_lead' OR NOT confirm_pledges @> '[{"role": "representative"}]')
WHERE confirm_pledges @> '[{"role": "student_lead"}]';
ALTER TABLE requirement ALTER COLUMN submitter_roles SET DEFAULT '{representative}',
  DROP CONSTRAINT requirement_confirm_roles_check,
  ADD CONSTRAINT requirement_confirm_roles_check CHECK (confirm_roles <@ ARRAY[
    'representative', 'cook', 'seller', 'ingredient_manager', 'performer', 'member', 'supervising_teacher']::text[]);

-- 確認の記録とお知らせの相手に残る役割も、今の名前にそろえる
UPDATE revision_confirmation SET roles = CASE WHEN 'representative' = ANY (roles)
  THEN array_remove(roles, 'student_lead') ELSE array_replace(roles, 'student_lead', 'representative') END
WHERE 'student_lead' = ANY (roles);
UPDATE announcement SET targets = (
  SELECT jsonb_agg(CASE WHEN t.v ->> 'role' = 'student_lead'
    THEN jsonb_set(t.v, '{role}', '"representative"') ELSE t.v END ORDER BY t.n)
  FROM jsonb_array_elements(targets) WITH ORDINALITY AS t (v, n))
WHERE targets @> '[{"role": "student_lead"}]';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_leads_participation(p uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p AND m.person_id = app_person()
                 AND m.role = 'representative')
$$;
-- +goose StatementEnd

-- +goose Down
-- 役割の値は戻せない（だれが学生責任者だったかは残らない）。前の版が動く形だけを戻す。
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_leads_participation(p uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p AND m.person_id = app_person()
                 AND m.role IN ('representative', 'student_lead'))
$$;
-- +goose StatementEnd
ALTER TABLE requirement ALTER COLUMN submitter_roles SET DEFAULT '{representative,student_lead}',
  DROP CONSTRAINT requirement_confirm_roles_check,
  ADD CONSTRAINT requirement_confirm_roles_check CHECK (confirm_roles <@ ARRAY[
    'representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member', 'supervising_teacher']::text[]);
ALTER TABLE invite_link DROP CONSTRAINT invite_link_role_check,
  ADD CONSTRAINT invite_link_role_check CHECK (role IN (
    'representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member'));
ALTER TABLE membership DROP CONSTRAINT membership_role_check,
  ADD CONSTRAINT membership_role_check CHECK (role IN (
    'representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member'));
