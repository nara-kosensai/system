-- 参加の担当教員（SPEC-10 10-FR-21・45）。担当教員は教員だけ。同じ年度に、1人の教員は1つの参加の担当だけ（兼任不可）
-- +goose Up
CREATE TABLE participation_advisor (
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  PRIMARY KEY (participation_id, person_id),
  UNIQUE (person_id, fiscal_year_id)
);

-- +goose Down
DROP TABLE participation_advisor;
