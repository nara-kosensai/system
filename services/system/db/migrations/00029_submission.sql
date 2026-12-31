-- 提出と改訂（SPEC-11 11-FR-20〜26）。提出は参加 × 要件ごとに1つ。改訂は提出のたびに増え、一度書いたら変えない。
-- 要件に締切後の扱い（11-FR-22）と、再提出の段（11-FR-24）を足す。既定は「締切後は受け付けない」「最初の段から」。
-- +goose Up
ALTER TABLE requirement
  ADD COLUMN late_policy text NOT NULL DEFAULT 'reject' CHECK (late_policy IN ('reject', 'accept_late')),
  ADD COLUMN resubmit_from_returned_stage boolean NOT NULL DEFAULT false;

CREATE TABLE submission (
  id                    uuid PRIMARY KEY,
  participation_id      uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  requirement_id        uuid NOT NULL REFERENCES requirement (id) ON DELETE CASCADE,
  respondent_person_id  uuid REFERENCES person (id) ON DELETE CASCADE, -- アンケートで respondent_scope = member のときだけ
  status                text NOT NULL CHECK (status IN ('not_started', 'draft', 'submitted', 'reviewing', 'approved', 'returned', 'rejected')),
  reason                text NOT NULL DEFAULT '', -- 直近の状態変更の理由（承認の取り消し など）
  current_stage         integer NOT NULL DEFAULT 0 CHECK (current_stage >= 0),
  late                  boolean NOT NULL DEFAULT false,
  draft                 jsonb NOT NULL DEFAULT '{}'::jsonb,
  draft_file_ids        jsonb NOT NULL DEFAULT '[]'::jsonb,
  version               integer NOT NULL DEFAULT 1, -- 下書きの版。If-Match で衝突を見る（11-FR-20）
  submitted_at          timestamptz,
  decided_at            timestamptz,
  updated_at            timestamptz NOT NULL,
  UNIQUE NULLS NOT DISTINCT (participation_id, requirement_id, respondent_person_id)
);

CREATE TABLE revision (
  id            uuid PRIMARY KEY,
  submission_id uuid NOT NULL REFERENCES submission (id) ON DELETE CASCADE,
  number        integer NOT NULL CHECK (number >= 1),
  data          jsonb NOT NULL,
  file_ids      jsonb NOT NULL DEFAULT '[]'::jsonb,
  submitted_by  uuid NOT NULL REFERENCES person (id),
  submitted_at  timestamptz NOT NULL,
  UNIQUE (submission_id, number)
);

-- +goose Down
DROP TABLE revision;
DROP TABLE submission;
ALTER TABLE requirement
  DROP COLUMN resubmit_from_returned_stage,
  DROP COLUMN late_policy;
