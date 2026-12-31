TEST_DATABASE_URL ?= postgres://hr:hr@localhost:5432/hr?sslmode=disable

# --- CI（make ci）。手順と意味は README.md の「make ci」---
# 各チェックは別のターゲットで、-j で並列に流す（Vitest だけは先に単独で流す。下の ci-web-test-run を参照）。
# -k で、失敗しても残りを最後まで流す。
# 失敗したものは [FAIL] と末尾のログを出し、最後は非0で終わる（成功時だけ "ci: all checks passed"）。
#   CI_FRESH=1  go test と Vitest（Vite+）のキャッシュを使わず、go test は毎回 -count=1 で流す（tests/e2e は常に -count=1）
#   CI_JOBS=n   同時に流すターゲットの上限（既定は無制限）。PostgreSQL の max_connections（既定 100）が足りないときに下げる
CI_FRESH      ?=
CI_JOBS       ?=
CI_LOG_DIR    := $(or $(TMPDIR),/tmp)/hr-ci-logs
GO_TEST_FLAGS := $(if $(CI_FRESH),-count=1,)
WEB_TEST      := $(if $(CI_FRESH),pnpm exec vp run --no-cache test:unit,pnpm test)

# ツールの置き場所（GOPATH/bin）。無いときだけ入れる。ファイルのターゲットにして、並列でも一度しか入れないようにする
GOBIN       := $(shell go env GOPATH)/bin
GOVULNCHECK := $(GOBIN)/govulncheck
GOSEC       := $(GOBIN)/gosec
BETTERLEAKS := $(or $(shell command -v betterleaks 2>/dev/null),$(GOBIN)/betterleaks)

# Go の環境。GOWORK=off（各 go.mod の replace で共通の部品を解決する。Docker と同じ）と、go.mod の toolchain に合わせる
go_env = export GOWORK=off GOTOOLCHAIN=$(shell awk '/^toolchain/{print $$2}' $(1)/go.mod) TEST_DATABASE_URL="$(TEST_DATABASE_URL)";

# 1つのチェックを流す。呼び出し側がシェル変数 name（表示名）・dir（場所）・cmd（コマンド）を設定してから使う。
# 成功は [ok]。失敗は [FAIL] と末尾のログを出して 1 で終わる。全文は $(CI_LOG_DIR) に残る
RUN_CHECK = log="$(CI_LOG_DIR)/$$(echo "$$name" | tr ' /' '__').log"; mkdir -p "$(CI_LOG_DIR)"; \
	if (cd "$$dir" && eval "$$cmd") > "$$log" 2>&1; then echo "[ok]   $$name"; \
	else echo "[FAIL] $$name"; tail -n 80 "$$log"; echo "[FAIL] $$name（全文: $$log）"; exit 1; fi

CI_CHECKS := \
	ci-go-libs-go-platform-vet ci-go-libs-go-platform-test ci-go-libs-go-platform-sec \
	ci-go-libs-go-audit-vet ci-go-libs-go-audit-test ci-go-libs-go-audit-sec \
	ci-go-libs-go-rp-vet ci-go-libs-go-rp-test ci-go-libs-go-rp-sec \
	ci-go-services-system-gen ci-go-services-system-vet ci-go-services-system-test ci-go-services-system-sec \
	ci-go-services-pos-gen ci-go-services-pos-vet ci-go-services-pos-test ci-go-services-pos-sec \
	ci-go-services-accounts-gen ci-go-services-accounts-vet ci-go-services-accounts-test ci-go-services-accounts-sec \
	ci-go-tests-e2e-vet ci-go-tests-e2e-test ci-go-tests-e2e-sec \
	ci-web-audit ci-web-lint ci-web-typecheck ci-web-test ci-web-manual ci-web-storybook \
	ci-secrets

.PHONY: ci ci-checks ci-web-install ci-web-audit ci-web-lint ci-web-typecheck ci-web-test ci-web-test-run ci-web-manual ci-web-storybook ci-secrets

# TEST_DATABASE_URL の指定（引数か環境変数）がなければ、使い捨ての PostgreSQL を起動して使う
CI_WITH_DB := $(if $(filter file,$(origin TEST_DATABASE_URL)),scripts/with-test-db.sh,)

ci:
	@$(CI_WITH_DB) $(MAKE) -s -k $(if $(CI_JOBS),-j$(CI_JOBS),-j) --output-sync=target ci-checks || { echo "ci: failed（上の [FAIL] を確認）"; exit 1; }
	@echo "ci: all checks passed"

ci-checks: $(CI_CHECKS)

# 1. ツールの導入（無いときだけ。Go のビルドで入るため時間がかかる）
$(GOVULNCHECK):
	go install golang.org/x/vuln/cmd/govulncheck@latest

$(GOSEC):
	go install github.com/securego/gosec/v2/cmd/gosec@latest

$(BETTERLEAKS):
	go install github.com/betterleaks/betterleaks/v2@latest

# 2. Go（モジュールごとに vet・test・sec を別のターゲットにして、並列に流す）
# 生成物（oapi-codegen・Wire）の検査。生成し直して差分があれば失敗する。
# tests/e2e は両方のサービスをソースからビルドして起動するため、この検査の後に流す
ci-go-services-system-gen: ci-web-test-run
	@name='services/system: generate'; dir=services/system; cmd='$(call go_env,services/system) $(MAKE) -s check-generate'; $(RUN_CHECK)

ci-go-services-accounts-gen: ci-web-test-run
	@name='services/accounts: generate'; dir=services/accounts; cmd='$(call go_env,services/accounts) $(MAKE) -s check-generate'; $(RUN_CHECK)

ci-go-services-pos-gen: ci-web-test-run
	@name='services/pos: generate'; dir=services/pos; cmd='$(call go_env,services/pos) $(MAKE) -s check-generate'; $(RUN_CHECK)

# gofmt と go vet
ci-go-libs-go-platform-vet: ci-web-test-run
	@name='libs/go/platform: gofmt, vet'; dir=libs/go/platform; cmd='$(call go_env,libs/go/platform) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-libs-go-audit-vet: ci-web-test-run
	@name='libs/go/audit: gofmt, vet'; dir=libs/go/audit; cmd='$(call go_env,libs/go/audit) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-libs-go-rp-vet: ci-web-test-run
	@name='libs/go/rp: gofmt, vet'; dir=libs/go/rp; cmd='$(call go_env,libs/go/rp) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-services-system-vet: ci-web-test-run
	@name='services/system: gofmt, vet'; dir=services/system; cmd='$(call go_env,services/system) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-services-accounts-vet: ci-web-test-run
	@name='services/accounts: gofmt, vet'; dir=services/accounts; cmd='$(call go_env,services/accounts) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-services-pos-vet: ci-web-test-run
	@name='services/pos: gofmt, vet'; dir=services/pos; cmd='$(call go_env,services/pos) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

ci-go-tests-e2e-vet: ci-web-test-run
	@name='tests/e2e: gofmt, vet'; dir=tests/e2e; cmd='$(call go_env,tests/e2e) test -z "$$(gofmt -l .)" || { gofmt -l .; false; }; go vet ./...'; $(RUN_CHECK)

# go test（DB を使うものは、テストごとに作る使い捨ての DB で動く）
ci-go-libs-go-platform-test: ci-web-test-run
	@name='libs/go/platform: go test'; dir=libs/go/platform; cmd='$(call go_env,libs/go/platform) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

ci-go-libs-go-audit-test: ci-web-test-run
	@name='libs/go/audit: go test'; dir=libs/go/audit; cmd='$(call go_env,libs/go/audit) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

ci-go-libs-go-rp-test: ci-web-test-run
	@name='libs/go/rp: go test'; dir=libs/go/rp; cmd='$(call go_env,libs/go/rp) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

# 割り当ての計算（HiGHS）の試験は、本番のイメージと同じ手順で作ったバイナリで流す（無いときだけ作る。初回は数分かかる）
HIGHS_BIN := services/system/.bin/highs
$(HIGHS_BIN):
	scripts/build-highs.sh

ci-go-services-system-test: export HIGHS_PATH := $(CURDIR)/$(HIGHS_BIN)
ci-go-services-system-test: $(HIGHS_BIN) ci-go-services-system-gen ci-web-test-run
	@name='services/system: go test'; dir=services/system; cmd='$(call go_env,services/system) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

ci-go-services-accounts-test: ci-go-services-accounts-gen ci-web-test-run
	@name='services/accounts: go test'; dir=services/accounts; cmd='$(call go_env,services/accounts) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

ci-go-services-pos-test: ci-go-services-pos-gen ci-web-test-run
	@name='services/pos: go test'; dir=services/pos; cmd='$(call go_env,services/pos) go test $(GO_TEST_FLAGS) ./...'; $(RUN_CHECK)

ci-go-tests-e2e-test: ci-go-services-system-gen ci-go-services-pos-gen ci-go-services-accounts-gen ci-web-test-run
	@name='tests/e2e: go test'; dir=tests/e2e; cmd='$(call go_env,tests/e2e) go test -count=1 ./...'; $(RUN_CHECK)

# govulncheck と gosec（-severity=medium -confidence=medium。誤検知は該当の行に理由つきの #nosec）
ci-go-libs-go-platform-sec: ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='libs/go/platform: govulncheck, gosec'; dir=libs/go/platform; cmd='$(call go_env,libs/go/platform) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-libs-go-audit-sec: ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='libs/go/audit: govulncheck, gosec'; dir=libs/go/audit; cmd='$(call go_env,libs/go/audit) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-libs-go-rp-sec: ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='libs/go/rp: govulncheck, gosec'; dir=libs/go/rp; cmd='$(call go_env,libs/go/rp) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-services-system-sec: ci-go-services-system-gen ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='services/system: govulncheck, gosec'; dir=services/system; cmd='$(call go_env,services/system) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-services-accounts-sec: ci-go-services-accounts-gen ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='services/accounts: govulncheck, gosec'; dir=services/accounts; cmd='$(call go_env,services/accounts) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-services-pos-sec: ci-go-services-pos-gen ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='services/pos: govulncheck, gosec'; dir=services/pos; cmd='$(call go_env,services/pos) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

ci-go-tests-e2e-sec: ci-go-services-system-gen ci-go-services-pos-gen ci-go-services-accounts-gen ci-web-test-run | $(GOVULNCHECK) $(GOSEC)
	@name='tests/e2e: govulncheck, gosec'; dir=tests/e2e; cmd='$(call go_env,tests/e2e) $(GOVULNCHECK) ./... && $(GOSEC) -exclude-generated -severity=medium -confidence=medium -quiet ./...'; $(RUN_CHECK)

# 3. web（install・audit の後に、lint・typecheck・test・ビルドを並列に流す）
ci-web-install:
	@name='web: pnpm install'; dir=.; cmd='pnpm install --frozen-lockfile'; $(RUN_CHECK)

# 本番に入る依存の既知の脆弱性（moderate 以上）があれば止める
ci-web-audit: ci-web-install ci-web-test-run
	@name='web: pnpm audit'; dir=.; cmd='pnpm audit --prod --audit-level=moderate'; $(RUN_CHECK)

ci-web-lint: ci-web-audit ci-web-test-run
	@name='web: lint'; dir=.; cmd='pnpm lint'; $(RUN_CHECK)

ci-web-typecheck: ci-web-audit ci-web-test-run
	@name='web: typecheck'; dir=.; cmd='pnpm typecheck'; $(RUN_CHECK)

# Vitest は、描画を時間内に待つ試験（findBy…）が多く、同時に重い処理（ビルド・型検査・Go の生成や試験など）が走ると
# 待ちが切れて、単独では通る試験が落ちる。そこで Vitest だけを先に流し、ほかのチェックは ci-web-test-run の後に流す。
# ci-web-test-run は失敗しても 0 で終わり（残りのチェックを止めない）、失敗は ci-web-test が伝える。
# Vitest の並列数は CI_WEB_TEST_WORKERS（既定 4）
CI_WEB_TEST_WORKERS ?= 4
CI_WEB_TEST_OK := $(CI_LOG_DIR)/web-test.ok

ci-web-test-run: ci-web-install
	@rm -f "$(CI_WEB_TEST_OK)"; \
	if (name='web: vitest'; dir=.; cmd='$(WEB_TEST) -- --maxWorkers=$(CI_WEB_TEST_WORKERS)'; $(RUN_CHECK)); then touch "$(CI_WEB_TEST_OK)"; fi

ci-web-test: ci-web-test-run
	@test -f "$(CI_WEB_TEST_OK)"

# 利用マニュアル（docs/manual）のビルド。リンク切れがあると失敗する
ci-web-manual: ci-web-audit ci-web-test-run
	@name='web: manual build'; dir=.; cmd='pnpm --filter manual build'; $(RUN_CHECK)

ci-web-storybook: ci-web-audit ci-web-test-run
	@name='web: storybook build'; dir=.; cmd='pnpm --filter @kosensai/ui build-storybook'; $(RUN_CHECK)

# 4. 秘密情報の混入（betterleaks。誤検知の除外は .betterleaks.toml）
ci-secrets: ci-web-test-run | $(BETTERLEAKS)
	@name='betterleaks'; dir=.; cmd='$(BETTERLEAKS) git . --redact --no-banner --config .betterleaks.toml'; $(RUN_CHECK)

# --- 開発の準備（go.work と .env.local・鍵・DB・Kosensai ID の登録。何度実行しても安全）---
.PHONY: gowork dev-setup

# go.work を作る（開発用。コミットしない）。モジュールは use で入れ、go の行は services/system/go.mod に合わせる
gowork:
	@test -f go.work || go work init
	go work use ./libs/go/platform ./libs/go/audit ./libs/go/rp ./services/system ./services/pos ./services/accounts ./tests/e2e
	go work edit -go=$$(awk '/^go /{print $$2}' services/system/go.mod)

# 一度だけの準備。中身は scripts/dev-setup.sh（docs: README.md の「Kosensai ID と一緒に起動する」）
dev-setup:
	bash scripts/dev-setup.sh
