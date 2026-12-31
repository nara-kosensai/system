-- 物販を模擬店に移し、団体の種類を展示・模擬店・企画の3つにする（SPEC-10 10-FR-21）。
-- 移す前の値は goods_to_shop_00100 に残し、Down で戻せるようにする。
-- 同じ団体・年度に模擬店と物販の両方があるとき、同じ年度に人数の規則か追加項目の定義が両方あるときは、
-- どちらを残すか決められないので、何も変えずに止める。エラーには対象の id を出す（流す前の確認は PR の precheck.sql）。
-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
  ids text;
BEGIN
  SELECT string_agg(g.organization_id::text || ' / ' || g.fiscal_year_id::text, ', ') INTO ids
  FROM participation g
  JOIN participation s ON s.organization_id = g.organization_id
    AND s.fiscal_year_id = g.fiscal_year_id AND s.kind = 'shop'
  WHERE g.kind = 'goods';
  IF ids IS NOT NULL THEN
    RAISE EXCEPTION '00100: 同じ団体・年度に模擬店と物販の両方があります（団体 / 年度: %）', ids;
  END IF;

  SELECT string_agg(DISTINCT g.fiscal_year_id::text, ', ') INTO ids
  FROM headcount_rule g
  JOIN headcount_rule s ON s.fiscal_year_id = g.fiscal_year_id AND s.kind = 'shop'
  WHERE g.kind = 'goods';
  IF ids IS NOT NULL THEN
    RAISE EXCEPTION '00100: 同じ年度に模擬店と物販の人数の規則があります（年度: %）', ids;
  END IF;

  SELECT string_agg(DISTINCT g.fiscal_year_id::text, ', ') INTO ids
  FROM participation_extra_schema g
  JOIN participation_extra_schema s ON s.fiscal_year_id = g.fiscal_year_id AND s.kind = 'shop'
  WHERE g.kind = 'goods';
  IF ids IS NOT NULL THEN
    RAISE EXCEPTION '00100: 同じ年度に模擬店と物販の追加項目の定義があります（年度: %）', ids;
  END IF;
END $$;
-- +goose StatementEnd

-- 戻すための記録（表名・行の鍵・移す前の値）
CREATE TABLE goods_to_shop_00100 (
  tbl     text NOT NULL,
  row_key text NOT NULL,
  old     jsonb NOT NULL,
  PRIMARY KEY (tbl, row_key)
);
INSERT INTO goods_to_shop_00100 SELECT 'participation', id::text, jsonb_build_object('kind', kind)
  FROM participation WHERE kind = 'goods';
INSERT INTO goods_to_shop_00100 SELECT 'headcount_rule', fiscal_year_id::text || '|' || role, to_jsonb(h)
  FROM headcount_rule h WHERE kind = 'goods';
INSERT INTO goods_to_shop_00100 SELECT 'participation_extra_schema', fiscal_year_id::text, to_jsonb(e)
  FROM participation_extra_schema e WHERE kind = 'goods';
INSERT INTO goods_to_shop_00100 SELECT 'lottery_draw', id::text, jsonb_build_object('kind', kind)
  FROM lottery_draw WHERE kind = 'goods';
INSERT INTO goods_to_shop_00100 SELECT 'requirement', id::text, to_jsonb(target_kinds)
  FROM requirement WHERE 'goods' = ANY (target_kinds);

UPDATE participation SET kind = 'shop' WHERE kind = 'goods';
UPDATE lottery_draw SET kind = 'shop' WHERE kind = 'goods';
-- 人数の規則と追加項目の定義は、物販の値だけがある年度では模擬店の値として残す
UPDATE headcount_rule SET kind = 'shop' WHERE kind = 'goods';
UPDATE participation_extra_schema SET kind = 'shop' WHERE kind = 'goods';
-- 回答を求める団体は、物販を模擬店に置き換えて重複をなくす（空の配列は「問わない」なのでそのまま）
UPDATE requirement
SET target_kinds = ARRAY(SELECT DISTINCT unnest(array_replace(target_kinds, 'goods', 'shop')) ORDER BY 1)
WHERE 'goods' = ANY (target_kinds);

-- 物販の種類を、新しく登録も保存もできないように外す
ALTER TABLE participation DROP CONSTRAINT participation_kind_check,
  ADD CONSTRAINT participation_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage'));
ALTER TABLE headcount_rule DROP CONSTRAINT headcount_rule_kind_check,
  ADD CONSTRAINT headcount_rule_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage'));
ALTER TABLE participation_extra_schema DROP CONSTRAINT participation_extra_schema_kind_check,
  ADD CONSTRAINT participation_extra_schema_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage'));
ALTER TABLE lottery_draw DROP CONSTRAINT lottery_draw_kind_check,
  ADD CONSTRAINT lottery_draw_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage'));
ALTER TABLE requirement DROP CONSTRAINT requirement_target_kinds_check,
  ADD CONSTRAINT requirement_target_kinds_check CHECK (target_kinds <@ ARRAY['exhibit', 'shop', 'stage']::text[]);

-- +goose Down
-- 記録から戻す。Up のあとに作った模擬店の人数の規則などは、戻す前に確かめること（同じ年度・役割の行は物販に戻る）。
ALTER TABLE participation DROP CONSTRAINT participation_kind_check,
  ADD CONSTRAINT participation_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods'));
ALTER TABLE headcount_rule DROP CONSTRAINT headcount_rule_kind_check,
  ADD CONSTRAINT headcount_rule_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods'));
ALTER TABLE participation_extra_schema DROP CONSTRAINT participation_extra_schema_kind_check,
  ADD CONSTRAINT participation_extra_schema_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods'));
ALTER TABLE lottery_draw DROP CONSTRAINT lottery_draw_kind_check,
  ADD CONSTRAINT lottery_draw_kind_check CHECK (kind IN ('exhibit', 'shop', 'stage', 'goods'));
ALTER TABLE requirement DROP CONSTRAINT requirement_target_kinds_check,
  ADD CONSTRAINT requirement_target_kinds_check CHECK (target_kinds <@ ARRAY['exhibit', 'shop', 'stage', 'goods']::text[]);

UPDATE participation p SET kind = 'goods'
  FROM goods_to_shop_00100 b WHERE b.tbl = 'participation' AND b.row_key = p.id::text;
UPDATE lottery_draw d SET kind = 'goods'
  FROM goods_to_shop_00100 b WHERE b.tbl = 'lottery_draw' AND b.row_key = d.id::text;
UPDATE headcount_rule h SET kind = 'goods'
  FROM goods_to_shop_00100 b
  WHERE b.tbl = 'headcount_rule' AND h.kind = 'shop'
    AND b.row_key = h.fiscal_year_id::text || '|' || h.role;
UPDATE participation_extra_schema e SET kind = 'goods'
  FROM goods_to_shop_00100 b
  WHERE b.tbl = 'participation_extra_schema' AND e.kind = 'shop' AND b.row_key = e.fiscal_year_id::text;
UPDATE requirement r SET target_kinds = ARRAY(SELECT jsonb_array_elements_text(b.old))
  FROM goods_to_shop_00100 b WHERE b.tbl = 'requirement' AND b.row_key = r.id::text;

DROP TABLE goods_to_shop_00100;
