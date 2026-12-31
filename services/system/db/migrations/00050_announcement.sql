-- お知らせの一斉配信の記録（SPEC-12 12-FR-30・31）。誰が・いつ・どの対象へ・何件送ったか。
-- +goose Up
CREATE TABLE announcement (
  id               uuid PRIMARY KEY,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  sent_by          uuid NOT NULL REFERENCES person (id),
  title            text NOT NULL,
  body             text NOT NULL DEFAULT '',
  link             text NOT NULL DEFAULT '',
  targets          jsonb NOT NULL,
  recipient_count  integer NOT NULL CHECK (recipient_count >= 0),
  created_at       timestamptz NOT NULL
);
CREATE INDEX announcement_year_idx ON announcement (fiscal_year_id, created_at DESC);

-- +goose Down
DROP TABLE announcement;
