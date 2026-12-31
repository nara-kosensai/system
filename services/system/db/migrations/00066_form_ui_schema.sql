-- 様式の UI Schema（SPEC-11 11-FR-02）。並び・見出し・説明・入力部品を決める。版ごとに固定する（11-FR-04）。
-- +goose Up
ALTER TABLE form_version ADD COLUMN ui_schema jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE form_version DROP COLUMN ui_schema;
