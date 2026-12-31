-- 提出前の確認（SPEC-11 11-FR-81）と公開後の編集（11-FR-82）の土台。
-- 古い Pod が動いている間（ローリング更新）も壊れないように、足すのは null を許す列・既定値のある列と、新しい表だけにする。
-- 既存の行は、要件の様式の版で form_version_id を埋める（改訂も、提出の時点の版は要件の版と同じだったため）。
-- +goose Up
ALTER TABLE requirement ADD COLUMN confirm_roles text[] NOT NULL DEFAULT '{}'
  CHECK (confirm_roles <@ ARRAY['representative', 'student_lead', 'cook', 'seller', 'ingredient_manager', 'performer', 'member', 'supervising_teacher']::text[]);

-- 確認の開始（確認中の時刻と開始した人）、下書きを最後に保存した人、下書きが従う様式の版
ALTER TABLE submission ADD COLUMN confirm_started_at timestamptz,
  ADD COLUMN confirm_started_by uuid REFERENCES person (id) ON DELETE SET NULL,
  ADD COLUMN draft_updated_by uuid REFERENCES person (id) ON DELETE SET NULL,
  ADD COLUMN form_version_id uuid REFERENCES form_version (id);
UPDATE submission s SET form_version_id = r.form_version_id FROM requirement r WHERE r.id = s.requirement_id;

-- 改訂が提出されたときの様式の版（改訂は変えない。古い改訂は要件の版と同じとみなす）
ALTER TABLE revision ADD COLUMN form_version_id uuid REFERENCES form_version (id);
UPDATE revision rv SET form_version_id = r.form_version_id FROM submission s JOIN requirement r ON r.id = s.requirement_id
WHERE s.id = rv.submission_id;

-- 確認した人の記録（対象者ごとに一件。同じ人の二度目は何もしない）
CREATE TABLE submission_confirmation (
  submission_id uuid NOT NULL REFERENCES submission (id) ON DELETE CASCADE,
  person_id     uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  confirmed_at  timestamptz NOT NULL,
  PRIMARY KEY (submission_id, person_id)
);
-- 見えない提出の確認は見せない。読めるかは提出と同じ（改訂と同じ決まり）
ALTER TABLE submission_confirmation ENABLE ROW LEVEL SECURITY;
ALTER TABLE submission_confirmation FORCE ROW LEVEL SECURITY;
CREATE POLICY submission_confirmation_visible ON submission_confirmation FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM submission s WHERE s.id = submission_confirmation.submission_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM submission s WHERE s.id = submission_confirmation.submission_id));

-- 確認の「やること」の対応表（審査の review_task と同じ決まり。版が変われば別の行になる）
CREATE TABLE confirm_task (
  submission_id uuid NOT NULL REFERENCES submission (id) ON DELETE CASCADE,
  version       integer NOT NULL,
  person_id     uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  item_id       uuid NOT NULL REFERENCES inbox_item (id) ON DELETE CASCADE,
  created_at    timestamptz NOT NULL,
  PRIMARY KEY (submission_id, version, person_id)
);

-- +goose Down
DROP TABLE confirm_task;
DROP POLICY submission_confirmation_visible ON submission_confirmation;
ALTER TABLE submission_confirmation NO FORCE ROW LEVEL SECURITY;
ALTER TABLE submission_confirmation DISABLE ROW LEVEL SECURITY;
DROP TABLE submission_confirmation;
ALTER TABLE revision DROP COLUMN form_version_id;
ALTER TABLE submission DROP COLUMN form_version_id,
  DROP COLUMN draft_updated_by,
  DROP COLUMN confirm_started_by,
  DROP COLUMN confirm_started_at;
ALTER TABLE requirement DROP COLUMN confirm_roles;
