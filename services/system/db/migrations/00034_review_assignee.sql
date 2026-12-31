-- 審査の担当（SPEC-11 11-FR-33）。担当教員は参加ごと、所管部門・主事・委員長などは年度の役割表で決める。
-- +goose Up
CREATE TABLE participation_teacher (
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  PRIMARY KEY (participation_id, person_id)
);

CREATE TABLE role_assignment (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  role           text NOT NULL CHECK (role IN ('department_staff', 'section', 'officer', 'committee_chair')),
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  PRIMARY KEY (fiscal_year_id, role, person_id)
);

-- +goose Down
DROP TABLE role_assignment;
DROP TABLE participation_teacher;
