#!/usr/bin/env bash
# 開発用の POS の初期データ（模擬店の参加・店舗・担当・商品 2 つ）。何度実行しても安全（固定の ID と ON CONFLICT DO NOTHING）。
#
#   - 年度・団体・参加（種類＝shop。SPEC-10）・店舗（コード dev-shop。営業中）を 1 つずつ
#   - 担当（店長）: single@example.test（開発用ログインの一般ユーザー。店長の画面を開ける）
#   - 商品 2 つ（たこ焼き・焼きそば。モバイルオーダーの対象）
#
# 前提: `docker compose up -d` と `make dev-setup`（KOS の DB のユーザーができていること）。
# 使い方: bash scripts/dev-seed-pos.sh   （または pnpm db:seed:pos）
# 担当の人は DEV_POS_MANAGER_EMAIL で変えられる。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

ENV_FILE="$ROOT/.env.local"
MANAGER_EMAIL="${DEV_POS_MANAGER_EMAIL:-single@example.test}"

die() { printf 'dev-seed-pos: %s\n' "$*" >&2; exit 1; }

# KOS の DB の接続先（.env.local の DATABASE_URL。無ければ compose の既定）
HR_DB_URL="$(grep -E '^DATABASE_URL=' "$ENV_FILE" 2>/dev/null | tail -1 | cut -d= -f2- || true)"
HR_DB_URL="${HR_DB_URL:-postgres://hr:hr@localhost:5432/hr}"

# psql（ローカル）か compose の postgres で、KOS の DB に SQL を流す
run_sql() {
  if command -v psql >/dev/null 2>&1; then
    psql -X -q -v ON_ERROR_STOP=1 -tA "${HR_DB_URL%%\?*}?sslmode=disable" -f -
  else
    docker compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -tA -U hr -d hr -f -
  fi
}

if [ -z "$(printf 'SELECT 1 FROM person LIMIT 1;' | run_sql 2>/dev/null || true)" ]; then
  die "KOS の DB に人がいません。先に make dev-setup を実行してください"
fi
if [ "$(printf "SELECT count(*) FROM person WHERE lower(email) = lower('%s');" "$MANAGER_EMAIL" | run_sql)" = "0" ]; then
  die "$MANAGER_EMAIL は KOS の人にいません（DEV_POS_MANAGER_EMAIL で別の人を指定できます）"
fi

run_sql <<SQL
BEGIN;

-- 年度・団体・参加（種類＝shop）。固定の ID（テストと同じ形）
INSERT INTO fiscal_year (id, number, name) VALUES ('6a000000-0000-4000-8000-000000000001', 9100, '開発用の年度')
  ON CONFLICT DO NOTHING;
INSERT INTO organization (id, name, kind) VALUES ('6a000000-0000-4000-8000-000000000002', '開発用の団体', 'club')
  ON CONFLICT DO NOTHING;
INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status)
  VALUES ('6a000000-0000-4000-8000-000000000003', '6a000000-0000-4000-8000-000000000002',
          '6a000000-0000-4000-8000-000000000001', 'shop', '開発用の模擬店', 'confirmed')
  ON CONFLICT DO NOTHING;

-- 店舗（参加に 1 つ。コードは dev-shop。営業中で、モバイルオーダーを受ける）
INSERT INTO pos_shop (id, participation_id, code, name, place, status, mobile_enabled)
  VALUES ('6a000000-0000-4000-8000-000000000004', '6a000000-0000-4000-8000-000000000003',
          'dev-shop', '開発用の店舗', '1号館', 'open', true)
  ON CONFLICT DO NOTHING;

-- 担当（店長）
INSERT INTO pos_shop_member (shop_id, person_id, role, source)
  SELECT '6a000000-0000-4000-8000-000000000004', id, 'manager', 'manual'
    FROM person WHERE lower(email) = lower('${MANAGER_EMAIL}')
  ON CONFLICT DO NOTHING;

-- 商品 2 つ（モバイルオーダーの対象）
INSERT INTO pos_product (id, shop_id, name, price, sort, needs_kitchen, mobile, visible) VALUES
  ('6a000000-0000-4000-8000-000000000010', '6a000000-0000-4000-8000-000000000004', 'たこ焼き', 500, 1, true, true, true),
  ('6a000000-0000-4000-8000-000000000011', '6a000000-0000-4000-8000-000000000004', '焼きそば', 400, 2, true, true, true)
  ON CONFLICT DO NOTHING;

COMMIT;
SQL

echo "dev-seed-pos: 店舗 dev-shop（担当: ${MANAGER_EMAIL}）と商品 2 つを用意しました"
