# Go のサーバー（docs/specs/01-platform.md）。ビルドの文脈はリポジトリのルート（docker build -f services/system/Dockerfile .）。
# 実行イメージは distroless（static、非 root）。読み取り専用のルートファイルシステムで動く。
# SPA（web/dist）をビルドし、.zst・.gz を作る。
# POS（模擬店のレジ）は別のサービス（services/pos。services/pos/Dockerfile）が配るので、ここでは作らない
FROM node:26@sha256:dbb2466ce9312874d6fb2e7424c0b85a11ba3da17d1c322d0760c78c47d031ff AS web
# renovate: datasource=npm depName=pnpm
ARG PNPM_VERSION=12.29.0
RUN npm install -g pnpm@${PNPM_VERSION}
WORKDIR /app
COPY pnpm-lock.yaml pnpm-workspace.yaml package.json ./
COPY web/package.json web/
COPY packages/ui/package.json packages/ui/
COPY packages/sso/package.json packages/sso/
COPY docs/manual/package.json docs/manual/
RUN pnpm install --frozen-lockfile --filter web... --filter manual...
COPY tsconfig.base.json ./
# web は共通の UI ライブラリ（@kosensai/ui、ソースのまま）を使う
COPY packages/ui packages/ui
# web は FedCM の RP の部品（@kosensai/sso、ソースのまま）も使う
COPY packages/sso packages/sso
COPY web web
# 画面（設定）に出すリビジョン。イメージのタグと同じ値を渡す
ARG VERSION=dev
RUN VITE_REVISION="${VERSION}" pnpm --filter web build
# 利用マニュアル（VitePress）をビルドして /manual/ に置く。Go が SPA と同じ STATIC_DIR から配る
COPY docs/manual docs/manual
# 仕様書も /manual/specs/ に出す
COPY docs/specs docs/specs
RUN pnpm --filter manual build \
 && cp -r docs/manual/.vitepress/dist web/dist/manual \
 && node web/scripts/precompress.mjs web/dist/manual

# HiGHS（混合整数計画のソルバー）。割り当ての計算は子プロセスとして呼ぶ（adapter/out/highs）。
# npm の highs（1.16.1）と同じ版の公式ソースを、sha256 を確かめて取り、
# musl で完全に静的なバイナリにする。実行イメージは distroless/static（libc も libstdc++ も無い）。
FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS highs-build
ARG HIGHS_VERSION=1.16.1
ARG HIGHS_SHA256=91c2c1ff3e062590f37fbc3e8f37d4107bae6e663fab63e1093bb3d209266a3b
# 並列数は最大 4（ビルドの同時実行の上限）
ARG HIGHS_JOBS=4
RUN apk add --no-cache build-base cmake ca-certificates wget
WORKDIR /src
RUN wget -qO highs.tar.gz "https://github.com/ERGO-Code/HiGHS/archive/refs/tags/v${HIGHS_VERSION}.tar.gz" \
 && echo "${HIGHS_SHA256}  highs.tar.gz" | sha256sum -c - \
 && tar xzf highs.tar.gz --strip-components=1 \
 && rm highs.tar.gz
RUN cmake -S . -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_STATIC_EXE=ON -DZLIB=OFF \
      -DBUILD_TESTING=OFF -DBUILD_EXAMPLES=OFF \
 && cmake --build build -j "${HIGHS_JOBS}" \
 && mkdir /out \
 && cp build/bin/highs /out/highs \
 && strip /out/highs

# scripts/build-highs.sh が、この段だけを作ってファイルを書き出すために使う
FROM scratch AS highs
COPY --from=highs-build /out/highs /highs

FROM golang:1.26 AS build
# 共通の部品（libs/go）は go.mod の replace で ../../libs/go/... を見る。go.work は使わない（GOWORK=off）
ENV GOWORK=off
WORKDIR /src/services/system
COPY libs /src/libs
COPY services/system/go.mod services/system/go.sum ./
RUN go mod download
COPY services/system/ ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/hr ./cmd/hr

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/hr /hr
# 割り当ての計算（HiGHS）。一時ファイルを /tmp に置くので、ルートが読み取り専用のときは /tmp に emptyDir が要る
COPY --from=highs /highs /usr/local/bin/highs
ENV HIGHS_PATH=/usr/local/bin/highs
COPY --from=web /app/web/dist /web/dist
ENV STATIC_DIR=/web/dist
USER nonroot:nonroot
EXPOSE 3001
ENTRYPOINT ["/hr"]
CMD ["serve"]
