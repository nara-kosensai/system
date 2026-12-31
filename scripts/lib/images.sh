# shellcheck shell=bash
# デプロイするイメージの共通の処理。scripts/deploy.sh と .github/workflows/deploy.yml が source して使う。
#
# イメージの中身は「Dockerfile と、それが COPY するファイル」で決まる。今デプロイされているコミットと比べて
# どれも変わっていなければ、ビルドせずに今のイメージ（タグ）をそのまま使う。
# 固定していないベースイメージ（golang:1.26 など）の更新は、ここでは分からない（取り込むときは deploy.sh --rebuild）。

REGISTRY="ghcr.io/fumikun"
ALL_IMAGES=(hr-system hr-pos hr-accounts)
# ステージング（manifest の hr-staging/）で動かすイメージ
STAGING_IMAGES=(hr-system hr-pos)

dockerfile_of() {
  case "$1" in
    hr-system) echo services/system/Dockerfile ;;
    hr-pos) echo services/pos/Dockerfile ;;
    hr-accounts) echo services/accounts/Dockerfile ;;
    *) return 1 ;;
  esac
}

# kustomization.yaml（$1）の images のうち、name が $2 のものの newTag を出す。該当がちょうど1つでなければ失敗する
get_image_tag() {
  awk -v name="$2" '
    /^[^[:space:]#-]/ { in_images = ($1 == "images:"); hit = 0 }
    in_images && /^[[:space:]]*- / { hit = ($2 == "name:" && $3 == name) }
    in_images && hit && $1 == "newTag:" { tag = $2; gsub(/["\047]/, "", tag); n++ }
    END { if (n != 1) exit 1; print tag }
  ' "$1"
}

# コミット $1 の Dockerfile $2 が、ビルドの文脈から COPY・ADD するパスを1行ずつ出す（--from= は除く）。
# 読み取れない書き方（JSON 形式・ヒアドキュメント・変数）があれば失敗する
context_paths() {
  git show "$1:$2" | awk '
    /^[[:space:]]*#/ { next }
    { line = line $0 }
    /\\[[:space:]]*$/ { sub(/\\[[:space:]]*$/, " ", line); next }
    {
      n = split(line, w, /[[:space:]]+/); line = ""
      i = (w[1] == "") ? 2 : 1
      cmd = toupper(w[i])
      if (cmd != "COPY" && cmd != "ADD") next
      while (n > 0 && w[n] == "") n--
      from = 0
      for (i++; i <= n && w[i] ~ /^--/; i++) if (w[i] ~ /^--from=/) from = 1
      if (from) next
      for (; i < n; i++) {
        if (w[i] ~ /^\[|^<<|\$/) exit 1
        print w[i]
      }
    }
  '
}

# イメージ $1 を、kustomization.yaml（$2）の今のタグからコミット $3 に上げるとき、ビルドし直す必要があるか。
# 0 = 要る、1 = 要らない（今のイメージのまま）。理由を標準エラーに出す。判断できないときは「要る」にする
image_needs_build() {
  local img="$1" kustomization="$2" sha="$3" dockerfile old paths changed
  local -a specs
  dockerfile="$(dockerfile_of "$img")" || return 0
  old="$(get_image_tag "$kustomization" "$REGISTRY/$img")" || { echo "$img: build（今のタグが分からない）" >&2; return 0; }
  if ! [[ "$old" =~ ^[0-9a-f]{40}$ ]]; then
    echo "$img: build（今のタグ $old がコミットの sha ではない）" >&2; return 0
  fi
  if ! git cat-file -e "$old^{commit}" 2>/dev/null \
    && ! git fetch --quiet origin "$old" 2>/dev/null; then
    echo "$img: build（今のコミット ${old:0:7} が手に入らない）" >&2; return 0
  fi
  paths="$(set -o pipefail; context_paths "$sha" "$dockerfile")" || { echo "$img: build（$dockerfile の COPY を読み取れない）" >&2; return 0; }
  mapfile -t specs <<<"$paths"
  # Go の試験（_test.go）はバイナリに入らないので除く。画面の試験は、Tailwind がクラス名を探す対象なので除かない
  changed="$(git diff --name-only --no-renames "$old" "$sha" -- \
    "$dockerfile" .dockerignore "${specs[@]}" ':(exclude,glob)**/*_test.go')" \
    || { echo "$img: build（${old:0:7} との差分を取れない）" >&2; return 0; }
  if [ -n "$changed" ]; then
    echo "$img: build（${old:0:7} から $(wc -l <<<"$changed") ファイル変更。例: $(head -n 1 <<<"$changed")）" >&2; return 0
  fi
  if ! docker buildx imagetools inspect "$REGISTRY/$img:$old" >/dev/null 2>&1; then
    echo "$img: build（変更はないが、今のイメージ ${old:0:7} をレジストリで確かめられない）" >&2; return 0
  fi
  echo "$img: keep（${old:0:7} から変更なし）" >&2
  return 1
}
