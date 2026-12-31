-- POS（模擬店のレジ。SPEC-21 の 21-FR-91・95）の RP のセッションを、HR のセッションと別の realm にする。
-- HR の既存の行は hr（既定）。どちらの Cookie も、もう一方の口では使えない（識別子は同じ session 表の中で区別する）。
-- +goose Up
ALTER TABLE session ADD COLUMN realm text NOT NULL DEFAULT 'hr' CHECK (realm IN ('hr', 'pos'));

-- +goose Down
ALTER TABLE session DROP COLUMN realm;
