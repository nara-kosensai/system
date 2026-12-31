-- Buddycom のライセンスの組（2026-12-22 の決定。SPEC-10 10-FR-55〜58・SPEC-08 08-FR-27・SPEC-16 16-FR-13 と 16-FR-1x）。
-- 組は高実（実行委員会・staff_assignment から決まる）・執行部・放送部の3つ。ライセンスは一つの共有の枠（契約の数）から組ごとに配る。
-- (1) 執行部・放送部の名簿（年度ごと。役職つき）。高実は名簿を持たない（スタッフの所属が名簿）。
-- (2) 組の管理者（年度ごと）。システムの管理者が任命する。組の管理者は、その組の名簿・招待・Buddycom の承認と CSV だけ。
-- (3) ライセンスの数（年度ごとの総数と、組ごとの配分）。配分のない組は 0 として扱う（承認は 409）。
-- (4) 割り当て（buddycom_grant）の「充当する組」（charged_group）。一人は一つの割り当てで一つの組に数える（二重に数えない）。
-- (5) 出力の差分（16-FR-13）のための、最後に反映済みとした割り当ての写し。
-- +goose Up

CREATE TABLE license_group (
  code text PRIMARY KEY CHECK (code IN ('committee', 'executive', 'broadcast')),
  name text NOT NULL,
  sort integer NOT NULL
);
INSERT INTO license_group (code, name, sort) VALUES
  ('committee', '高実（実行委員会）', 1), ('executive', '執行部', 2), ('broadcast', '放送部', 3);

-- 執行部・放送部の名簿（年度ごと）。役職は自由な文字列（会長・副会長・書記・会計・一般など）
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

-- 組の管理者（年度ごと）。人は HR に有効な人であること（名簿の人でなくてもよい）
CREATE TABLE license_group_admin (
  group_code     text NOT NULL REFERENCES license_group (code),
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  granted_by     uuid NOT NULL REFERENCES person (id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_code, fiscal_year_id, person_id)
);
CREATE INDEX license_group_admin_person_idx ON license_group_admin (person_id);

-- ライセンスの数（年度ごとの契約の総数）と、組ごとの配分。配分の合計が総数を超えたら、画面で警告する
CREATE TABLE license_plan (
  fiscal_year_id uuid PRIMARY KEY REFERENCES fiscal_year (id) ON DELETE CASCADE,
  total          integer NOT NULL CHECK (total >= 0),
  updated_by     uuid NOT NULL REFERENCES person (id),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE license_allocation (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  group_code     text NOT NULL REFERENCES license_group (code),
  allocated      integer NOT NULL CHECK (allocated >= 0),
  updated_by     uuid NOT NULL REFERENCES person (id),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (fiscal_year_id, group_code)
);

-- 充当する組。承認のときに決めて持つ（承認していない割り当ては NULL でよい）。
-- 既存の承認済みの割り当ては、これまでの実行委員の分（高実）として扱う。
ALTER TABLE buddycom_grant ADD COLUMN charged_group text REFERENCES license_group (code);
UPDATE buddycom_grant SET charged_group = 'committee' WHERE approved_at IS NOT NULL;
ALTER TABLE buddycom_grant ADD CONSTRAINT buddycom_grant_charged_key CHECK (approved_at IS NULL OR charged_group IS NOT NULL);

-- 差分の出力の反映済みの写し（組ごと。反映済みと記録した時点で、その組に入っていた割り当て）
CREATE TABLE buddycom_license_applied (
  grant_id    uuid PRIMARY KEY REFERENCES buddycom_grant (id) ON DELETE CASCADE,
  group_code  text NOT NULL REFERENCES license_group (code),
  login_id    text NOT NULL,
  applied_at  timestamptz NOT NULL,
  batch_id    uuid NOT NULL
);
CREATE INDEX buddycom_license_applied_group_idx ON buddycom_license_applied (group_code);

-- 出力と反映の記録（誰が・どの組を・何件反映したか）
CREATE TABLE buddycom_license_batch (
  id           uuid PRIMARY KEY,
  group_code   text NOT NULL REFERENCES license_group (code),
  added        integer NOT NULL CHECK (added >= 0),
  removed      integer NOT NULL CHECK (removed >= 0),
  applied_by   uuid NOT NULL REFERENCES person (id),
  applied_at   timestamptz NOT NULL DEFAULT now()
);

-- 招待のリンクの属性に「組（執行部・放送部）・年度・役職」を足す（10-FR-56）。参加のリンクとは両立しない
ALTER TABLE invite_link
  ADD COLUMN license_group          text REFERENCES license_group (code),
  ADD COLUMN license_fiscal_year_id uuid REFERENCES fiscal_year (id),
  ADD COLUMN license_title          text,
  ADD CONSTRAINT invite_link_license_key CHECK (
    (license_group IS NULL) = (license_fiscal_year_id IS NULL)
    AND (license_group IS NULL) = (license_title IS NULL)
    AND NOT (license_group IS NOT NULL AND participation_id IS NOT NULL)
    AND (license_group IS NULL OR license_group <> 'committee')
  );

-- +goose Down
ALTER TABLE invite_link DROP CONSTRAINT invite_link_license_key, DROP COLUMN license_title, DROP COLUMN license_fiscal_year_id, DROP COLUMN license_group;
DROP TABLE buddycom_license_batch;
DROP TABLE buddycom_license_applied;
ALTER TABLE buddycom_grant DROP CONSTRAINT buddycom_grant_charged_key;
ALTER TABLE buddycom_grant DROP COLUMN charged_group;
DROP TABLE license_allocation;
DROP TABLE license_plan;
DROP TABLE license_group_admin;
DROP TABLE license_group_member;
DROP TABLE license_group;
