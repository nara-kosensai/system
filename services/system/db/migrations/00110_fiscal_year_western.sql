-- 年度を西暦だけで表す（2026・2027…）。fiscal_year.number を「第N回」の数字から西暦の年度に、name を「2026年度」に変える。
-- 回は1年に1つずつ進むので、1件の西暦が分かれば、残りは同じ差を足せばよい（前年＝number - 1 の関係も変わらない）。
-- 西暦は、名前の「2026年度」、会期の初日、準備の開始、名前の中の西暦の順に探す。どれもないときは第60回＝2026年度（SPEC-02）、
-- 回が小さいとき（試しに作った 1 など）は作った日の年度とする。すでに西暦のもの（2000以上）は、番号を変えない。

-- +goose Up
WITH guess AS (
  SELECT number, is_current, created_at, COALESCE(
      substring(name from '(20[0-9]{2})年度')::int,
      extract(year from days[1] - interval '3 months')::int,
      extract(year from prep_from - interval '3 months')::int,
      substring(name from '20[0-9]{2}')::int) AS year
  FROM fiscal_year WHERE number < 2000
), diff AS (
  SELECT COALESCE(year, CASE WHEN number >= 50 THEN number + 1966
      ELSE extract(year from (created_at AT TIME ZONE 'Asia/Tokyo') - interval '3 months')::int END) - number AS n
  FROM guess ORDER BY year IS NULL, is_current DESC, number DESC LIMIT 1
)
UPDATE fiscal_year SET number = number + diff.n FROM diff WHERE number < 2000;
UPDATE fiscal_year SET name = number || '年度' WHERE number BETWEEN 2000 AND 2100;
COMMENT ON COLUMN fiscal_year.number IS '年度（西暦。2026 など）';

-- +goose Down
-- 元の回と名前は残していないので戻せない（番号の一意と前後の順は、西暦のままでも変わらない）
COMMENT ON COLUMN fiscal_year.number IS NULL;
