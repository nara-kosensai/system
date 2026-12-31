#!/usr/bin/env bash
# 性能計測（pnpm perf）用の、大きめのデータを入れる。必ず空の専用のデータベースに対して実行する:
#   docker compose exec postgres createdb -U hr hr_perf
#   (cd services/system && DATABASE_URL=postgres://hr:hr@localhost:5432/hr_perf go run ./cmd/hr migrate up)
#   DATABASE_URL=postgres://hr:hr@localhost:5432/hr_perf pnpm perf:seed
set -euo pipefail

: "${DATABASE_URL:?DATABASE_URL に計測用のデータベースを指定してください}"
sql="$(dirname "${BASH_SOURCE[0]}")/seed.sql"
if command -v psql >/dev/null 2>&1; then
  psql -X -q -v ON_ERROR_STOP=1 "$DATABASE_URL" -f "$sql"
else
  # psql がなければ、docker compose の postgres の中のものを使う
  db="${DATABASE_URL##*/}"
  docker compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U hr -d "${db%%\?*}" <"$sql"
fi
