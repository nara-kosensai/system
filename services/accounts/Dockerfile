# Kosensai ID（services/accounts）のサーバー。ビルドの文脈はリポジトリのルート（docker build -f services/accounts/Dockerfile .）。
# 実行イメージは distroless（static、非 root）。マイグレーションは実行ファイルに埋め込まれている（accounts migrate up）。
FROM golang:1.26 AS build
# 共通の部品（libs/go）は go.mod の replace で ../../libs/go/... を見る。go.work は使わない（GOWORK=off）
ENV GOWORK=off
WORKDIR /src/services/accounts
COPY libs /src/libs
COPY services/accounts/go.mod services/accounts/go.sum ./
RUN go mod download
COPY services/accounts/ ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/accounts ./cmd/accounts

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/accounts /accounts
USER nonroot:nonroot
EXPOSE 3002
ENTRYPOINT ["/accounts"]
CMD ["serve"]
