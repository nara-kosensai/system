# POS（模擬店のレジ。pos.nara-kosensai.com。SPEC-21）のサーバー。ビルドの文脈はリポジトリのルート（docker build -f services/pos/Dockerfile .）。
# 実行イメージは distroless（static、非 root）。読み取り専用のルートファイルシステムで動く。
# DB は KOS（services/system）と共用する。表の移行は services/system/db/migrations が持つので、ここではマイグレーションを流さない。
# POS の SPA（packages/pos-ui/dist）をビルドし、.zst・.gz を作る。Go が POS_STATIC_DIR から配る。

# --- 1. SPA（packages/pos-ui）---
FROM node:26@sha256:dbb2466ce9312874d6fb2e7424c0b85a11ba3da17d1c322d0760c78c47d031ff AS web
# renovate: datasource=npm depName=pnpm
ARG PNPM_VERSION=12.29.0
RUN npm install -g pnpm@${PNPM_VERSION}
WORKDIR /app
COPY pnpm-lock.yaml pnpm-workspace.yaml package.json ./
COPY packages/ui/package.json packages/ui/
COPY packages/sso/package.json packages/sso/
COPY packages/pos-ui/package.json packages/pos-ui/
RUN pnpm install --frozen-lockfile --filter @kosensai/pos-ui...
COPY tsconfig.base.json ./
# pos-ui は共通の UI ライブラリ（@kosensai/ui）と FedCM の部品（@kosensai/sso）をソースのまま使う
COPY packages/ui packages/ui
COPY packages/sso packages/sso
COPY packages/pos-ui packages/pos-ui
# 変種（.zst・.gz）を作る。スクリプトは Node の標準ライブラリだけを使う
COPY web/scripts/precompress.mjs web/scripts/precompress.mjs
RUN pnpm --filter @kosensai/pos-ui build \
 && node web/scripts/precompress.mjs packages/pos-ui/dist

# --- 2. Go のサーバー ---
FROM golang:1.26 AS build
# 共通の部品（libs/go）は go.mod の replace で ../../libs/go/... を見る。go.work は使わない（GOWORK=off）
ENV GOWORK=off
WORKDIR /src/services/pos
COPY libs /src/libs
COPY services/pos/go.mod services/pos/go.sum ./
RUN go mod download
COPY services/pos/ ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/pos ./cmd/pos

# --- 3. 実行イメージ ---
# バイナリ（/pos-server）と SPA の置き場（/pos/dist）の名前がぶつからないように、バイナリは /pos-server に置く
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/pos /pos-server
COPY --from=web /app/packages/pos-ui/dist /pos/dist
ENV POS_STATIC_DIR=/pos/dist
USER nonroot:nonroot
EXPOSE 3003
ENTRYPOINT ["/pos-server"]
CMD ["serve"]
