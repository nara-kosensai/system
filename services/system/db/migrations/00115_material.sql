-- 団体に見せる資料の置き場（SPEC-25）。2026-12-29 の決定。
-- +goose Up

CREATE TABLE material (
  id                uuid PRIMARY KEY,
  fiscal_year_id    uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  title             text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
  description       text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
  -- 対象（フォームの対象と同じ形。11-FR-10）。条件は、種類が一つのときだけ付けられる
  target_kinds      text[] NOT NULL CHECK (cardinality(target_kinds) > 0 AND target_kinds <@ ARRAY['exhibit', 'shop', 'stage']),
  target_conditions jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(target_conditions) = 'array'),
  ask_confirm       boolean NOT NULL DEFAULT false,
  current_version   integer NOT NULL DEFAULT 1 CHECK (current_version >= 1),
  created_by        uuid NOT NULL REFERENCES person (id),
  created_at        timestamptz NOT NULL,
  updated_at        timestamptz NOT NULL,
  deleted_at        timestamptz                       -- 消した資料。確認の記録を残すため、行は消さない
);
CREATE INDEX material_year_idx ON material (fiscal_year_id) WHERE deleted_at IS NULL;

-- 版。差し替えるたびに一つ増える
CREATE TABLE material_version (
  material_id uuid NOT NULL REFERENCES material (id) ON DELETE CASCADE,
  number      integer NOT NULL CHECK (number >= 1),
  file_id     uuid NOT NULL REFERENCES file_object (id),
  created_by  uuid NOT NULL REFERENCES person (id),
  created_at  timestamptz NOT NULL,
  PRIMARY KEY (material_id, number)
);
CREATE INDEX material_version_file_idx ON material_version (file_id);

-- 団体ごとの確認。版ごとに持つので、差し替えると、また未確認になる
CREATE TABLE material_confirmation (
  material_id      uuid NOT NULL,
  version          integer NOT NULL,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  person_id        uuid NOT NULL REFERENCES person (id),
  confirmed_at     timestamptz NOT NULL,
  PRIMARY KEY (material_id, version, participation_id),
  FOREIGN KEY (material_id, version) REFERENCES material_version (material_id, number) ON DELETE CASCADE
);

-- 資料が、その参加に見えるか
CREATE FUNCTION material_shown_to(m material, p participation) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT m.deleted_at IS NULL AND p.fiscal_year_id = m.fiscal_year_id AND p.status <> 'rejected'
     AND p.kind = ANY (m.target_kinds) AND extra_matches(p.extra, m.target_conditions)
$$;

-- 資料が見える参加の人（構成員・担当教員）は、今の版のファイルを読める。前の版はスタッフだけ
CREATE POLICY file_object_material_visible ON file_object FOR SELECT
  USING (EXISTS (SELECT 1 FROM material_version v JOIN material m ON m.id = v.material_id AND m.current_version = v.number
                 JOIN participation p ON material_shown_to(m, p)
                 WHERE v.file_id = file_object.id AND app_in_participation(p.id)));

-- +goose Down
DROP POLICY file_object_material_visible ON file_object;
DROP FUNCTION material_shown_to(material, participation);
DROP TABLE material_confirmation;
DROP TABLE material_version;
DROP TABLE material;
