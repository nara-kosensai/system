-- 要件（SPEC-11 11-FR-10）: 年度の中で、何を・いつまでに・誰が出すか。様式は公開した版を使う。
-- +goose Up
CREATE TABLE requirement (
  id               uuid PRIMARY KEY,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  name             text NOT NULL,
  kind             text NOT NULL CHECK (kind IN ('document', 'survey')),
  form_version_id  uuid NOT NULL REFERENCES form_version (id),
  target_kind      text CHECK (target_kind IN ('exhibit', 'shop', 'stage', 'goods')),
  required         boolean NOT NULL,
  opens_at         timestamptz,
  due_at           timestamptz,
  status           text NOT NULL CHECK (status IN ('draft', 'published')),
  created_at       timestamptz NOT NULL
);

-- +goose Down
DROP TABLE requirement;
