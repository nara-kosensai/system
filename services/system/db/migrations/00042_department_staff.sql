-- 部門（部・課の二段）と、年度ごとの有効（10-FR-02）、スタッフの所属（10-FR-03）
-- +goose Up
CREATE TABLE department (
  id        uuid PRIMARY KEY,
  parent_id uuid REFERENCES department (id),
  name      text NOT NULL CHECK (name <> ''),
  sort      integer NOT NULL DEFAULT 0,
  legacy_id text UNIQUE
);

CREATE TABLE department_edition (
  department_id  uuid NOT NULL REFERENCES department (id) ON DELETE CASCADE,
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  active         boolean NOT NULL,
  PRIMARY KEY (department_id, fiscal_year_id)
);

CREATE TABLE staff_assignment (
  id             uuid PRIMARY KEY,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  department_id  uuid NOT NULL REFERENCES department (id) ON DELETE CASCADE,
  position       text NOT NULL CHECK (position IN ('chair', 'vice_chair', 'head', 'section_head', 'member')),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (person_id, fiscal_year_id, department_id)
);

-- +goose Down
DROP TABLE staff_assignment;
DROP TABLE department_edition;
DROP TABLE department;
