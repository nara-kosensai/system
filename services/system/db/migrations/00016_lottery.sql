-- 抽選の記録（SPEC-10 10-FR-33）。種・候補・当選を残し、同じ結果を再現できるようにする。
-- +goose Up
CREATE TABLE lottery_draw (
  id              uuid PRIMARY KEY,
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  kind            text NOT NULL CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods')),
  seed            bytea NOT NULL CHECK (octet_length(seed) = 32),
  draw_count      integer NOT NULL CHECK (draw_count > 0),
  candidate_ids   uuid[] NOT NULL,
  winner_ids      uuid[] NOT NULL,
  drawn_by        uuid NOT NULL REFERENCES person (id),
  drawn_at        timestamptz NOT NULL
);

-- +goose Down
DROP TABLE lottery_draw;
