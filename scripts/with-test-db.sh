#!/usr/bin/env bash
# 使い捨ての PostgreSQL を Docker で起動し、TEST_DATABASE_URL に入れてコマンドを流す。終わったら（失敗・中断でも）消す。
# ポートは空いているものを Docker が選ぶため、5432 を別のプロジェクトが使っていても動く。
#   使い方: scripts/with-test-db.sh <コマンド> [引数...]
set -euo pipefail

if ! docker info >/dev/null 2>&1; then
  echo "with-test-db: Docker が使えません。Docker を起動するか、TEST_DATABASE_URL を指定してください" >&2
  exit 1
fi

# イメージは CI（.github/workflows/ci.yml）と同じ。試験は並列に DB を作るため、接続の上限を既定の 100 から上げる
id=$(docker run -d --rm -e POSTGRES_USER=hr -e POSTGRES_PASSWORD=hr -e POSTGRES_DB=hr \
  -p 127.0.0.1::5432 postgres:17-alpine -c max_connections=300)
trap 'docker rm -f "$id" >/dev/null 2>&1 || true' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# 初期化中の一時サーバーは TCP を受けないので、-h 127.0.0.1 で本起動を待つ
for _ in $(seq 120); do
  if docker exec "$id" pg_isready -q -h 127.0.0.1 -U hr; then ready=1; break; fi
  sleep 0.5
done
if [ -z "${ready:-}" ]; then
  echo "with-test-db: PostgreSQL が 60 秒以内に起動しませんでした" >&2
  exit 1
fi

port=$(docker port "$id" 5432/tcp | head -n1)
export TEST_DATABASE_URL="postgres://hr:hr@127.0.0.1:${port##*:}/hr?sslmode=disable"
"$@"
