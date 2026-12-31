-- 抽選の記録を消す（2026-12-27 の決定。SPEC-10 10-FR-33）。抽選は会場でのくじ引きで行い、システムでは扱わない。
-- 記録（候補・当選・実行した人）も一緒に消える。抽選の API を外した版を出した後に流す。

-- +goose Up
DROP TABLE lottery_draw;

-- +goose Down
-- 表の形だけを戻す。消した記録は戻らない（必要ならバックアップから戻す）。
CREATE TABLE lottery_draw (
  id              uuid PRIMARY KEY,
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  kind            text NOT NULL CHECK (kind IN ('exhibit', 'shop', 'stage')),
  seed            bytea NOT NULL CHECK (octet_length(seed) = 32),
  draw_count      integer NOT NULL CHECK (draw_count > 0),
  candidate_ids   uuid[] NOT NULL,
  winner_ids      uuid[] NOT NULL,
  drawn_by        uuid NOT NULL REFERENCES person (id),
  drawn_at        timestamptz NOT NULL
);
