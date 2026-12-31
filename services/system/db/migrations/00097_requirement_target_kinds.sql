-- 要件の対象を、参加の種類の複数にする（SPEC-11 11-FR-10）。空の配列は、対象を問わない（全部）。
-- +goose Up
ALTER TABLE requirement ADD COLUMN target_kinds text[] NOT NULL DEFAULT '{}'
  CHECK (target_kinds <@ ARRAY['exhibit', 'shop', 'stage', 'goods']::text[]);
UPDATE requirement SET target_kinds = ARRAY[target_kind] WHERE target_kind IS NOT NULL;
ALTER TABLE requirement DROP COLUMN target_kind;

-- +goose Down
-- 複数の種類は、元の形（一つか、問わない）では表せない。先頭の一つだけ残すと対象の団体が抜けるので、問わないに戻す。
ALTER TABLE requirement ADD COLUMN target_kind text CHECK (target_kind IN ('exhibit', 'shop', 'stage', 'goods'));
UPDATE requirement SET target_kind = target_kinds[1] WHERE cardinality(target_kinds) = 1;
ALTER TABLE requirement DROP COLUMN target_kinds;
