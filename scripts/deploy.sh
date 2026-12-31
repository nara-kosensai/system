#!/usr/bin/env bash
# イメージを手元でビルドして ghcr.io に push し、nara-kosensai/manifest のイメージタグを書き換える。
# .github/workflows/deploy.yml の build-and-deploy と同じことを、GitHub Actions を使わずに行う（検査は含まない。先に make ci を流す）。
# manifest に push すると、ArgoCD が本番に反映する。
#
#   scripts/deploy.sh                    3つのイメージすべて
#   scripts/deploy.sh hr-system          指定したイメージだけ（hr-system・hr-pos・hr-accounts）
#   scripts/deploy.sh --dry-run          ビルドと manifest の差分の表示だけ（どこにも push しない）
#   scripts/deploy.sh --rebuild          変更がないイメージも作り直す（ベースイメージの更新を取り込むとき）
#   scripts/deploy.sh --staging          本番ではなくステージングに反映する（hr-system と hr-pos。どのブランチからでもよい）
#   scripts/deploy.sh --yes              確認を省く
#
# - ビルドするのは HEAD のコミット。コミットしていない変更は入らない
# - 今デプロイされている版から中身（Dockerfile と、それが COPY するファイル）が変わらないイメージは、
#   ビルドせずに今のタグのままにする（scripts/lib/images.sh）
# - タグはコミットの sha。同じタグが ghcr.io にあれば、上書きせずにそれを使う
# - manifest は一時ディレクトリに clone する（手元の clone には触らない）
#
# 必要なもの: docker（buildx）、ghcr.io へのログイン（write:packages）、manifest への push 権限
# 環境変数: MANIFEST_REPO（既定 git@github.com:nara-kosensai/manifest.git）
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
# REGISTRY・ALL_IMAGES・dockerfile_of・image_needs_build
# shellcheck source=scripts/lib/images.sh
. "$ROOT/scripts/lib/images.sh"

MANIFEST_REPO="${MANIFEST_REPO:-git@github.com:nara-kosensai/manifest.git}"
KUSTOMIZATION="hr/kustomization.yaml"
TARGET="本番"
PLATFORM="linux/amd64"

log() { printf '==> %s\n' "$*"; }
die() { printf 'deploy: %s\n' "$*" >&2; exit 1; }
usage() { awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "${BASH_SOURCE[0]}"; }

# kustomization.yaml の images のうち、name が $2 のものの newTag を $3 にする。該当がちょうど1つでなければ失敗する
# （images に項目が無いのは、manifest に新しいイメージを足す前に流したということ。黙って飛ばさない）
set_image_tag() {
  local file="$1" name="$2" tag="$3"
  awk -v name="$name" -v tag="$tag" '
    /^[^[:space:]#-]/ { in_images = ($1 == "images:"); hit = 0 }
    in_images && /^[[:space:]]*- / { hit = ($2 == "name:" && $3 == name) }
    in_images && hit && $1 == "newTag:" { sub(/newTag:.*/, "newTag: " tag); n++ }
    { print }
    END { exit n == 1 ? 0 : 1 }
  ' "$file" > "$file.tmp" || { rm -f "$file.tmp"; return 1; }
  mv "$file.tmp" "$file"
}

DRY_RUN=
REBUILD=
STAGING=
YES=
IMAGES=()
for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --rebuild) REBUILD=1 ;;
    --staging) STAGING=1 ;;
    -y | --yes) YES=1 ;;
    -h | --help) usage; exit 0 ;;
    -*) die "unknown option: $arg" ;;
    *) dockerfile_of "$arg" >/dev/null || die "unknown image: $arg (hr-system, hr-pos, hr-accounts)"; IMAGES+=("$arg") ;;
  esac
done
if [ -n "$STAGING" ]; then
  KUSTOMIZATION="hr-staging/kustomization.yaml"
  TARGET="ステージング"
  [ ${#IMAGES[@]} -gt 0 ] || IMAGES=("${STAGING_IMAGES[@]}")
fi
[ ${#IMAGES[@]} -gt 0 ] || IMAGES=("${ALL_IMAGES[@]}")

for c in git docker awk tar; do
  command -v "$c" >/dev/null 2>&1 || die "$c not found"
done
docker buildx version >/dev/null 2>&1 || die "docker buildx not found"

SHA="$(git rev-parse HEAD)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# --- 1. 確認 --------------------------------------------------------------------
log "commit: $(git log -1 --format='%h %s') ($(git rev-parse --abbrev-ref HEAD))"
log "target: $TARGET（$KUSTOMIZATION）"
log "images: ${IMAGES[*]}"
[ -z "$(git status --porcelain)" ] || log "warning: uncommitted changes are not included"
[ -n "$(git branch -r --contains "$SHA")" ] || log "warning: this commit is not pushed to origin"

if [ -z "$DRY_RUN" ] && [ -z "$YES" ]; then
  [ -t 0 ] || die "not a terminal; pass --yes to deploy without confirmation"
  read -r -p "${TARGET}に反映します。よろしいですか？ [y/N] " answer
  case "$answer" in y | Y | yes) ;; *) die "aborted" ;; esac
fi

# 時間のかかるビルドの前に clone して、権限と書き換えの可否を確かめる
log "clone manifest"
git clone --quiet --depth 1 --branch main "$MANIFEST_REPO" "$TMP/manifest"

# 変更がないイメージは外す（タグを書き換えないので、本番の Pod も入れ替わらない）
if [ -z "$REBUILD" ]; then
  log "compare with deployed images"
  CHANGED=()
  for img in "${IMAGES[@]}"; do
    # 項目が無いときは、ここでは残し、下の set_image_tag で止める
    if image_needs_build "$img" "$TMP/manifest/$KUSTOMIZATION" "$SHA"; then CHANGED+=("$img"); fi
  done
  if [ ${#CHANGED[@]} -eq 0 ]; then
    log "done: no image has changed (use --rebuild to build anyway)"
    exit 0
  fi
  IMAGES=("${CHANGED[@]}")
fi

for img in "${IMAGES[@]}"; do
  set_image_tag "$TMP/manifest/$KUSTOMIZATION" "$REGISTRY/$img" "$SHA" \
    || die "$KUSTOMIZATION の images に $REGISTRY/$img の項目（newTag）が1つ無い、または複数ある。manifest に $img の Deployment と images の項目を足してから流し直す（docs/manual/admin/deploy.md）"
done

# --- 2. ビルド ------------------------------------------------------------------
# 文脈はコミットの中身だけにする（.gitignore のファイルや変更中のファイルを入れない）
mkdir "$TMP/src"
git archive "$SHA" | tar -x -C "$TMP/src"

TO_PUSH=()
for img in "${IMAGES[@]}"; do
  ref="$REGISTRY/$img:$SHA"
  if [ -z "$DRY_RUN" ] && docker buildx imagetools inspect "$ref" >/dev/null 2>&1; then
    log "skip $img (already in registry)"
    continue
  fi
  args=(--platform "$PLATFORM" --file "$TMP/src/$(dockerfile_of "$img")" --tag "$ref" --build-arg "VERSION=$SHA" --load)
  log "build $img"
  docker buildx build "${args[@]}" "$TMP/src"
  TO_PUSH+=("$ref")
done

if [ -n "$DRY_RUN" ]; then
  log "dry run: manifest diff (nothing pushed)"
  git -C "$TMP/manifest" --no-pager diff
  exit 0
fi

# --- 3. push（すべてのビルドが通ってから） --------------------------------------
for ref in ${TO_PUSH[@]+"${TO_PUSH[@]}"}; do
  log "push $ref"
  docker push "$ref"
done

# --- 4. manifest ----------------------------------------------------------------
cd "$TMP/manifest"
if git diff --quiet; then
  log "manifest is already up to date"
  exit 0
fi
git --no-pager diff
# [skip ci] で manifest 側の CI の再トリガーを防ぐ（deploy.yml と同じ）
git commit --quiet -m "deploy: update ${STAGING:+staging }${IMAGES[*]} image tag to $SHA [skip ci]" -- "$KUSTOMIZATION"
# ビルド中に manifest が進んでいたら、取り込んでから push する
for attempt in 1 2 3; do
  git pull --quiet --rebase origin main || die "manifest was changed concurrently; run again"
  if git push --quiet origin HEAD:main; then
    log "done: ArgoCD will sync $SHA"
    exit 0
  fi
  log "push to manifest failed (attempt $attempt)"
done
die "could not push to manifest"
