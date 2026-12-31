-- 審査の担当を自由に作れるようにし（11-FR-11・33）、段の中で共有する審査の下書きを足す（11-FR-37〜39）。
-- 決まった役割は担当教員（参加ごと）と主事・主事補（学校の権限にも使う）だけを残す。
-- 今まで使っていた所管部門のスタッフ・課の担当・委員長は、段か担当に使われているものだけ、名前を変えられる担当として引き継ぐ。
-- +goose Up
CREATE TABLE reviewer_role (
  key        text PRIMARY KEY CHECK (length(key) BETWEEN 1 AND 64),
  name       text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 50),
  builtin    boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO reviewer_role (key, name, builtin) VALUES
  ('supervising_teacher', '担当教員', true),
  ('officer', '主事・主事補', true);
INSERT INTO reviewer_role (key, name)
SELECT v.key, v.name FROM (VALUES
  ('department_staff', '所管部門のスタッフ'),
  ('section', '課の担当'),
  ('committee_chair', '委員長')) AS v (key, name)
WHERE EXISTS (SELECT 1 FROM review_stage s WHERE s.role = v.key)
   OR EXISTS (SELECT 1 FROM role_assignment a WHERE a.role = v.key);

ALTER TABLE review_stage DROP CONSTRAINT review_stage_role_check,
  ADD CONSTRAINT review_stage_role_fkey FOREIGN KEY (role) REFERENCES reviewer_role (key);
-- 担当教員は参加ごとに決めるので、役割表には載せない
ALTER TABLE role_assignment DROP CONSTRAINT role_assignment_role_check,
  ADD CONSTRAINT role_assignment_role_check CHECK (role <> 'supervising_teacher'),
  ADD CONSTRAINT role_assignment_role_fkey FOREIGN KEY (role) REFERENCES reviewer_role (key) ON DELETE CASCADE;

-- 審査の下書き。改訂 × 段ごとに、段の担当で共有する。kind は comment（コメント）か reason（差し戻し・却下の理由。段に一つ）。
-- segments は [{"personId","text"}]。つなぐと body になり、どの部分を誰が書いたかを表す（サーバーが前の版との差から作る）。
-- editors は [{"personId","at"}]。消しただけの人も残す。
CREATE TABLE review_draft (
  id            uuid PRIMARY KEY,
  submission_id uuid NOT NULL REFERENCES submission (id) ON DELETE CASCADE,
  revision_id   uuid NOT NULL REFERENCES revision (id) ON DELETE CASCADE,
  stage_ord     integer NOT NULL CHECK (stage_ord >= 1),
  kind          text NOT NULL CHECK (kind IN ('comment', 'reason')),
  pointer       text NOT NULL DEFAULT '',
  parent_id     uuid REFERENCES comment (id) ON DELETE CASCADE,
  body          text NOT NULL CHECK (length(body) <= 2000),
  segments      jsonb NOT NULL,
  editors       jsonb NOT NULL,
  version       integer NOT NULL DEFAULT 1,
  created_by    uuid NOT NULL REFERENCES person (id),
  created_at    timestamptz NOT NULL,
  updated_at    timestamptz NOT NULL
);
CREATE INDEX review_draft_stage_idx ON review_draft (revision_id, stage_ord);
CREATE INDEX review_draft_submission_idx ON review_draft (submission_id);
CREATE UNIQUE INDEX review_draft_reason_idx ON review_draft (revision_id, stage_ord) WHERE kind = 'reason';
-- 団体の構成員には見せない。職員のほかは、その参加の担当教員だけ（段の担当かはアプリが確かめる）
ALTER TABLE review_draft ENABLE ROW LEVEL SECURITY;
ALTER TABLE review_draft FORCE ROW LEVEL SECURITY;
CREATE POLICY review_draft_visible ON review_draft FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (
    SELECT 1 FROM submission s JOIN participation_advisor a ON a.participation_id = s.participation_id
    WHERE s.id = review_draft.submission_id AND a.person_id = app_person()))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (
    SELECT 1 FROM submission s JOIN participation_advisor a ON a.participation_id = s.participation_id
    WHERE s.id = review_draft.submission_id AND a.person_id = app_person()));

-- 審査の下書きから公開したコメントは、段と、部分ごとの書いた人を残す（審査者にだけ見せる）
ALTER TABLE comment ADD COLUMN stage_ord integer, ADD COLUMN segments jsonb;
ALTER TABLE review ADD COLUMN reason_segments jsonb;

-- +goose Down
ALTER TABLE review DROP COLUMN reason_segments;
ALTER TABLE comment DROP COLUMN segments, DROP COLUMN stage_ord;
DROP TABLE review_draft;
-- 自由に作った担当は、前の形では表せないので消す
ALTER TABLE role_assignment DROP CONSTRAINT role_assignment_role_fkey, DROP CONSTRAINT role_assignment_role_check;
DELETE FROM role_assignment WHERE role NOT IN ('department_staff', 'section', 'officer', 'committee_chair');
ALTER TABLE role_assignment ADD CONSTRAINT role_assignment_role_check CHECK (role IN ('department_staff', 'section', 'officer', 'committee_chair'));
ALTER TABLE review_stage DROP CONSTRAINT review_stage_role_fkey;
DELETE FROM review_stage WHERE role NOT IN ('department_staff', 'section', 'supervising_teacher', 'officer', 'committee_chair');
ALTER TABLE review_stage ADD CONSTRAINT review_stage_role_check CHECK (role IN ('department_staff', 'section', 'supervising_teacher', 'officer', 'committee_chair'));
DROP TABLE reviewer_role;
