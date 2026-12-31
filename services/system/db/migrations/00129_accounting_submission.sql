-- 提出（会計の担当が、立替の領収書を選んで1回の提出にまとめる）。1枚の領収書は1つの提出だけに入る。
-- +goose Up
CREATE TABLE accounting_submission (
  id             uuid PRIMARY KEY,
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  -- 任意のタイトル（空なら一覧に振込日を出す）
  title          text NOT NULL DEFAULT '' CHECK (char_length(title) <= 100),
  created_by     uuid NOT NULL REFERENCES person (id),
  created_at     timestamptz NOT NULL
);
ALTER TABLE accounting_submission ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_submission_bypass ON accounting_submission USING (app_bypass());

CREATE TABLE accounting_submission_receipt (
  submission_id uuid NOT NULL REFERENCES accounting_submission (id) ON DELETE CASCADE,
  -- 主キーは領収書の id。1枚の領収書は1つの提出にしか入らない
  receipt_id    uuid PRIMARY KEY REFERENCES accounting_receipt (id)
);
ALTER TABLE accounting_submission_receipt ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_submission_receipt_bypass ON accounting_submission_receipt USING (app_bypass());

-- +goose Down
DROP TABLE accounting_submission_receipt;
DROP TABLE accounting_submission;
