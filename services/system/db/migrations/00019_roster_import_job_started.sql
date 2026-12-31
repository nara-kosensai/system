-- 取込ジョブの開始時刻。実行中のまま止まったジョブ（サーバーの停止など）を、しばらくして取り直すために使う。
-- +goose Up
ALTER TABLE roster_import_job ADD COLUMN started_at timestamptz;

-- +goose Down
ALTER TABLE roster_import_job DROP COLUMN started_at;
