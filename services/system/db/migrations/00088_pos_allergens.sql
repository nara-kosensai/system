-- 模擬店の商品のアレルゲンの表示（SPEC-21 21-FR-10）。
-- null は「まだ登録していない」、空の配列は「登録した結果、該当なし」。来場者には別の言葉で見せる（未登録を「なし」と読ませない）。
-- 品目の名前はアプリ（pos/domain の Allergens）で確かめる（制度の改正で増えるため、DB の制約にはしない）。
-- +goose Up
ALTER TABLE pos_product ADD COLUMN allergens text[];

-- +goose Down
ALTER TABLE pos_product DROP COLUMN allergens;
