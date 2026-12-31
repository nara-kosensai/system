-- 教員の担当の例外（SPEC-10 10-FR-45・49）。同じ年度に一人の教員が二つ以上の参加の担当になることを、管理者が理由つきで認める。
-- 取り消しは消さず revoked_at を入れる（記録を残す）。一人一参加の確かめはアプリ（directory の SetAdvisors）で行うので、DB の一意制約は外す。
-- +goose Up
ALTER TABLE participation_advisor DROP CONSTRAINT participation_advisor_person_id_fiscal_year_id_key;

CREATE TABLE person_rule_exception (
  id              uuid PRIMARY KEY,
  fiscal_year_id  uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  rule            text NOT NULL,
  person_id       uuid NOT NULL REFERENCES person (id),
  reason          text NOT NULL CHECK (btrim(reason) <> ''),
  granted_by      uuid NOT NULL REFERENCES person (id),
  granted_at      timestamptz NOT NULL,
  revoked_at      timestamptz
);

-- 有効な例外は、年度・ルール・人の組ごとに一つだけ
CREATE UNIQUE INDEX person_rule_exception_active ON person_rule_exception (fiscal_year_id, rule, person_id) WHERE revoked_at IS NULL;

-- +goose Down
DROP TABLE person_rule_exception;
ALTER TABLE participation_advisor ADD CONSTRAINT participation_advisor_person_id_fiscal_year_id_key UNIQUE (person_id, fiscal_year_id);
