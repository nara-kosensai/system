-- 権限が上の印（elevated）を取りやめる（決定 2026-12-22）。2つ目の確認は、管理者にも一般の人にも任意になった。
-- HR から Kosensai ID へ印を送る口（PUT /internal/accounts/{id}/elevated・スコープ accounts:account.elevated）も使わない。
-- 00007 は適用済みの環境があるので編集せず、ここで列とスコープを落とす。

-- +goose Up
ALTER TABLE account DROP COLUMN elevated;

-- HR のサービスのクライアントに許していたスコープを外す（使う口がもうない）
UPDATE oidc_client SET allowed_scopes = array_remove(allowed_scopes, 'accounts:account.elevated')
  WHERE 'accounts:account.elevated' = ANY (allowed_scopes);

-- +goose Down
ALTER TABLE account ADD COLUMN elevated boolean NOT NULL DEFAULT false;
