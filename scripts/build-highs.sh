#!/usr/bin/env bash
# HiGHS（割り当ての計算のソルバー）の静的バイナリを、Dockerfile の highs 段だけで作り、
# services/system/.bin/highs に書き出す。開発と試験で HIGHS_PATH に指定して使う。イメージは作らない。
#   使い方: scripts/build-highs.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="$root/services/system/.bin"

if ! docker info >/dev/null 2>&1; then
  echo "build-highs: Docker が使えません。Docker を起動してから実行してください" >&2
  exit 1
fi

mkdir -p "$out"
docker build --target highs --output "type=local,dest=$out" \
  -f "$root/services/system/Dockerfile" "$root"
chmod +x "$out/highs"
echo "HIGHS_PATH=$out/highs"
