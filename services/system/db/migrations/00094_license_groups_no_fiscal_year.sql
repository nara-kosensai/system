-- Buddycom のライセンスの組から年度を外す（2026-12-22 の決定。SPEC-10 10-FR-55〜58・SPEC-16 16-FR-15〜19）。
-- 本番にはまだ年度がないため、ライセンスの数・配分・名簿・組の管理者は年度に依らない。
-- ライセンスの数と配分は一定の設定。名簿と組の管理者は人ごと・組ごと。年度の切り替えは「名簿をリセット」（システムの管理者）。
-- 00093 は適用済みのまま変えない。ここでは年度ごとの行を、組・人ごとにいちばん新しい更新の一行に縮める。
-- 更新者（updated_by・granted_by）は、CLI（hr licenses）の操作では空（システムの操作）。

-- +goose Up

-- (1) 年度ごとの行を一時的に写す（縮めた結果）
CREATE TEMP TABLE lp_keep AS
  SELECT total, updated_by, updated_at FROM license_plan ORDER BY updated_at DESC LIMIT 1;
CREATE TEMP TABLE la_keep AS
  SELECT DISTINCT ON (group_code) group_code, allocated, updated_by, updated_at
  FROM license_allocation ORDER BY group_code, updated_at DESC;
CREATE TEMP TABLE lm_keep AS
  SELECT DISTINCT ON (group_code, person_id) group_code, person_id, title, created_at, updated_at
  FROM license_group_member ORDER BY group_code, person_id, updated_at DESC;
CREATE TEMP TABLE lg_keep AS
  SELECT DISTINCT ON (group_code, person_id) group_code, person_id, granted_by, created_at
  FROM license_group_admin ORDER BY group_code, person_id, created_at DESC;

DROP TABLE license_plan;
DROP TABLE license_allocation;
DROP TABLE license_group_member;
DROP TABLE license_group_admin;

-- (2) 契約の総数は一行の設定（id = 1）
CREATE TABLE license_plan (
  id          integer PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  total       integer NOT NULL CHECK (total >= 0),
  updated_by  uuid REFERENCES person (id),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO license_plan (id, total, updated_by, updated_at)
  SELECT 1, total, updated_by, updated_at FROM lp_keep;

-- (3) 組ごとの配分
CREATE TABLE license_allocation (
  group_code  text PRIMARY KEY REFERENCES license_group (code),
  allocated   integer NOT NULL CHECK (allocated >= 0),
  updated_by  uuid REFERENCES person (id),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO license_allocation (group_code, allocated, updated_by, updated_at)
  SELECT group_code, allocated, updated_by, updated_at FROM la_keep;

-- (4) 執行部・放送部の名簿（人ごと・組ごと。役職は自由な文字列）
CREATE TABLE license_group_member (
  group_code  text NOT NULL REFERENCES license_group (code) CHECK (group_code <> 'committee'),
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  title       text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_code, person_id)
);
CREATE INDEX license_group_member_person_idx ON license_group_member (person_id);
INSERT INTO license_group_member (group_code, person_id, title, created_at, updated_at)
  SELECT group_code, person_id, title, created_at, updated_at FROM lm_keep;

-- (5) 組の管理者（人ごと・組ごと）
CREATE TABLE license_group_admin (
  group_code  text NOT NULL REFERENCES license_group (code),
  person_id   uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  granted_by  uuid REFERENCES person (id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_code, person_id)
);
CREATE INDEX license_group_admin_person_idx ON license_group_admin (person_id);
INSERT INTO license_group_admin (group_code, person_id, granted_by, created_at)
  SELECT group_code, person_id, granted_by, created_at FROM lg_keep;

DROP TABLE lp_keep;
DROP TABLE la_keep;
DROP TABLE lm_keep;
DROP TABLE lg_keep;

-- (6) 招待のリンクの組の属性から年度を外す（組・役職だけ）
ALTER TABLE invite_link DROP CONSTRAINT invite_link_license_key;
ALTER TABLE invite_link DROP COLUMN license_fiscal_year_id;
ALTER TABLE invite_link ADD CONSTRAINT invite_link_license_key CHECK (
    (license_group IS NULL) = (license_title IS NULL)
    AND NOT (license_group IS NOT NULL AND participation_id IS NOT NULL)
    AND (license_group IS NULL OR license_group <> 'committee')
  );

-- +goose Down

-- 年度を外す前の形に戻す。年度のない行は、今の年度（is_current）に入れる。
-- 今の年度がないのに行があるときは、NOT NULL の違反で止まる（戻すために年度を作ってから動かす）。

CREATE TEMP TABLE lp_back AS SELECT total, updated_by, updated_at FROM license_plan;
CREATE TEMP TABLE la_back AS SELECT group_code, allocated, updated_by, updated_at FROM license_allocation;
CREATE TEMP TABLE lm_back AS SELECT group_code, person_id, title, created_at, updated_at FROM license_group_member;
CREATE TEMP TABLE lg_back AS SELECT group_code, person_id, granted_by, created_at FROM license_group_admin;

DROP TABLE license_plan;
DROP TABLE license_allocation;
DROP TABLE license_group_member;
DROP TABLE license_group_admin;

CREATE TABLE license_plan (
  fiscal_year_id uuid PRIMARY KEY REFERENCES fiscal_year (id) ON DELETE CASCADE,
  total          integer NOT NULL CHECK (total >= 0),
  updated_by     uuid NOT NULL REFERENCES person (id),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
INSERT INTO license_plan (fiscal_year_id, total, updated_by, updated_at)
  SELECT (SELECT id FROM fiscal_year WHERE is_current), total, updated_by, updated_at FROM lp_back;

CREATE TABLE license_allocation (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  group_code     text NOT NULL REFERENCES license_group (code),
  allocated      integer NOT NULL CHECK (allocated >= 0),
  updated_by     uuid NOT NULL REFERENCES person (id),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (fiscal_year_id, group_code)
);
INSERT INTO license_allocation (fiscal_year_id, group_code, allocated, updated_by, updated_at)
  SELECT (SELECT id FROM fiscal_year WHERE is_current), group_code, allocated, updated_by, updated_at FROM la_back;

CREATE TABLE license_group_member (
  group_code     text NOT NULL REFERENCES license_group (code) CHECK (group_code <> 'committee'),
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  title          text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_code, fiscal_year_id, person_id)
);
CREATE INDEX license_group_member_person_idx ON license_group_member (person_id);
INSERT INTO license_group_member (group_code, fiscal_year_id, person_id, title, created_at, updated_at)
  SELECT group_code, (SELECT id FROM fiscal_year WHERE is_current), person_id, title, created_at, updated_at FROM lm_back;

CREATE TABLE license_group_admin (
  group_code     text NOT NULL REFERENCES license_group (code),
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  granted_by     uuid NOT NULL REFERENCES person (id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_code, fiscal_year_id, person_id)
);
CREATE INDEX license_group_admin_person_idx ON license_group_admin (person_id);
INSERT INTO license_group_admin (group_code, fiscal_year_id, person_id, granted_by, created_at)
  SELECT group_code, (SELECT id FROM fiscal_year WHERE is_current), person_id, granted_by, created_at FROM lg_back;

DROP TABLE lp_back;
DROP TABLE la_back;
DROP TABLE lm_back;
DROP TABLE lg_back;

ALTER TABLE invite_link DROP CONSTRAINT invite_link_license_key;
ALTER TABLE invite_link ADD COLUMN license_fiscal_year_id uuid REFERENCES fiscal_year (id);
UPDATE invite_link SET license_fiscal_year_id = (SELECT id FROM fiscal_year WHERE is_current) WHERE license_group IS NOT NULL;
ALTER TABLE invite_link ADD CONSTRAINT invite_link_license_key CHECK (
    (license_group IS NULL) = (license_fiscal_year_id IS NULL)
    AND (license_group IS NULL) = (license_title IS NULL)
    AND NOT (license_group IS NOT NULL AND participation_id IS NOT NULL)
    AND (license_group IS NULL OR license_group <> 'committee')
  );
