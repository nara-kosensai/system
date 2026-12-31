-- 要件の設定（SPEC-11 11-FR-10・77・79）。提出できる役割、締切後に回答者を見せるか、結果を対象の参加に見せるか。
-- 既定は「代表者と学生責任者が出す」「回答者を見せる」「結果は見せない」。
-- +goose Up
ALTER TABLE requirement
  ADD COLUMN submitter_roles text[] NOT NULL DEFAULT '{representative,student_lead}',
  ADD COLUMN show_respondent boolean NOT NULL DEFAULT true,
  ADD COLUMN results_public boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE requirement
  DROP COLUMN results_public,
  DROP COLUMN show_respondent,
  DROP COLUMN submitter_roles;
