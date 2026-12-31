# Kosensai ID（accounts）の開発用の操作。CI も同じ target を使う。
TEST_DATABASE_URL ?= postgres://hr:hr@localhost:5432/hr?sslmode=disable

.PHONY: generate check-generate test vet build run migrate

# OpenAPI（x-authz の検査 → oapi-codegen）の生成物を作り直す
# 生成物は go のバージョンで変わる（埋め込みの仕様書の圧縮）ので、go.mod の toolchain で作る（CI と同じ）
GO_TOOLCHAIN := $(shell awk '/^toolchain/{print $$2}' go.mod)

generate:
	GOWORK=off GOTOOLCHAIN=$(GO_TOOLCHAIN) go generate ./...

# 生成物が元（openapi.yaml など）と一致するか（ずれたら CI を失敗させる。01-FR-05）
# 作り直す前と後を比べる（git とは比べない。直して作り直したものは、コミットの前でも通る）
GEN_SUM = find internal/api -name '*.gen.go' -o -name '*_gen.go' | LC_ALL=C sort | xargs sha256sum
check-generate:
	@before="$$($(GEN_SUM))"; $(MAKE) -s generate || exit 1; \
	if [ "$$before" != "$$($(GEN_SUM))" ]; then \
		echo "生成物が古いままでした。作り直したので、差分を確かめてコミットしてください:"; \
		git diff --stat -- internal/api; exit 1; \
	fi

vet:
	GOWORK=off go vet ./...
	test -z "$$(gofmt -l .)" || (gofmt -l . && false)

test:
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) GOWORK=off go test -count=1 ./...

build:
	CGO_ENABLED=0 GOWORK=off go build -trimpath -o bin/accounts ./cmd/accounts

migrate:
	GOWORK=off go run ./cmd/accounts migrate up

# 開発: ACCOUNTS_DATABASE_URL・ID_PUBLIC_ORIGIN などを環境変数で渡して起動する
run:
	GOWORK=off go run ./cmd/accounts serve
