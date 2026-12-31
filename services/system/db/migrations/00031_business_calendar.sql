-- 休業日（SPEC-12 12-FR-22）。祝日と学校の休業日を is_holiday = true で入れる。土日は表に入れなくてよい。
-- +goose Up
CREATE TABLE business_calendar (
  day         date PRIMARY KEY,
  is_holiday  boolean NOT NULL,
  note        text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE business_calendar;
