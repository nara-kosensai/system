-- 審査プロセスが始まった時刻（SPEC-11 11-FR-35）。段の期限（営業日）を数えるもと。審査を開いたとき・次の段へ進んだときに入れる。
-- +goose Up
ALTER TABLE submission ADD COLUMN stage_started_at timestamptz;

-- +goose Down
ALTER TABLE submission DROP COLUMN stage_started_at;
