-- レート制限の記録（SPEC-19 19-FR-30）。スライディングウィンドウの記録。レプリカ間で共有する。古い行は定期的に消す。
-- +goose Up
CREATE TABLE rate_limit_hit (
  id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  key     text NOT NULL,
  at      timestamptz NOT NULL
);
CREATE INDEX rate_limit_hit_key_at_idx ON rate_limit_hit (key, at);

-- +goose Down
DROP TABLE rate_limit_hit;
