-- 提出を記録する（記録したら中身を変えられない）。記録前は「作成中」。
-- +goose Up
ALTER TABLE accounting_submission
  ADD COLUMN recorded_at timestamptz,
  ADD COLUMN recorded_by uuid REFERENCES person (id);

-- +goose Down
ALTER TABLE accounting_submission
  DROP COLUMN recorded_by,
  DROP COLUMN recorded_at;
