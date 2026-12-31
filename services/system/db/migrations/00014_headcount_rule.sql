-- 役割ごとの人数の規則の、年度ごとの値（SPEC-10 10-FR-47）。なければ既定（domain.DefaultHeadcount）。
-- +goose Up
CREATE TABLE headcount_rule (
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  kind            text NOT NULL CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods')),
  role            text NOT NULL,
  min_count       integer NOT NULL CHECK (min_count >= 0),
  max_count       integer CHECK (max_count IS NULL OR max_count >= min_count),
  PRIMARY KEY (fiscal_year_id, kind, role)
);

-- +goose Down
DROP TABLE headcount_rule;
