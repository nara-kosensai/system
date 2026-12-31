-- 様式（SPEC-11 11-FR-01・04）。様式は版を持ち、公開した版は変えられない。提出は版に固定する。
-- +goose Up
CREATE TABLE form_template (
  id         uuid PRIMARY KEY,
  name       text NOT NULL,
  created_at timestamptz NOT NULL
);

CREATE TABLE form_version (
  id           uuid PRIMARY KEY,
  template_id  uuid NOT NULL REFERENCES form_template (id) ON DELETE CASCADE,
  number       integer NOT NULL,
  schema       jsonb NOT NULL,
  published_at timestamptz,
  UNIQUE (template_id, number)
);

-- +goose Down
DROP TABLE form_version;
DROP TABLE form_template;
