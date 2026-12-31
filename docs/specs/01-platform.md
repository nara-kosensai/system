# SPEC-01 Go 基盤

- 計画書: §3 / フェーズ: P1 / 依存: なし
- 共通の約束: [README](README.md) §2

## 1. 目的

全モジュールが同じ作り方で書けるよう、Go のバックエンドの骨格・規約・横断機能・CI を用意する。この SPEC の成果物の上に、他のすべての SPEC を載せる。

## 2. 範囲

**含む**: リポジトリ構成、モジュール境界の強制、DI（Wire）、HTTP 層とミドルウェア、OpenAPI からのコード生成、DB アクセス（pgx・sqlc）とマイグレーション（goose）、トランザクション、ジョブキュー（River）、アウトボックス、設定の読み込みと起動時検証、ログ・トレース・メトリクス、ヘルスチェック、グレースフルシャットダウン、CI、コンテナイメージ。

**含まない**: 認証（SPEC-03）、認可（SPEC-09）、各業務モジュール。

## 3. リポジトリ構成

```
/
├── services/system/
│   ├── cmd/hr/main.go           # サブコマンド: serve | worker | migrate | seed
│   ├── api/openapi.yaml
│   ├── internal/
│   │   ├── platform/            # config, db, tx, httpx, log, otel, clock, idgen, crypto, lifecycle, outbox, jobs
│   │   ├── authz/  audit/
│   │   ├── identity/ idp/ directory/ documents/ notify/ stage/ staffing/ operations/
│   │   └── <module>/{domain,app,adapter/in,adapter/out}/
│   ├── db/migrations/  db/queries/<module>/
│   └── wire.go / wire_gen.go
├── services/pos/                # 模擬店のレジ（SPEC-21）。別のプロセス・別のイメージ（hr-pos）。DB は services/system と共用
├── apps/web/                    # 既存の web を移す（SPEC-17）
├── packages/{tokens,ui,icons}/  # SPEC-18
```

## 4. 機能要件

| ID       | 要件                                                                                                                                                                                                                          | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 01-FR-01 | 各モジュールは `domain`・`app`・`adapter/in`・`adapter/out` の4層を持ち、依存は外→内だけ。`domain` は標準ライブラリ以外を import しない                                                                                       | 必須 |
| 01-FR-02 | モジュール間の呼び出しは、相手の `port` パッケージ（公開インターフェースと DTO）経由だけ。違反は CI（`go-arch-lint`）で失敗する                                                                                               | 必須 |
| 01-FR-03 | 各モジュールは `wire.ProviderSet` を1つ公開し、`services/system/wire.go` で束ねる。テスト用にインメモリ実装の `ProviderSet` を持てる                                                                                          | 必須 |
| 01-FR-04 | 設定（クライアント ID など）がない外部連携は、Provider を登録しない（例: はてなの鍵がなければ、はてなのボタンも出ない）                                                                                                       | 必須 |
| 01-FR-05 | `api/openapi.yaml` から `oapi-codegen`（strict server）でサーバーのインターフェースを生成し、ハンドラはそれを実装する。生成物と YAML がずれたら CI で失敗する                                                                 | 必須 |
| 01-FR-06 | `x-authz` のないオペレーションがあれば、生成の段階で失敗する（SPEC-09）                                                                                                                                                       | 必須 |
| 01-FR-07 | DB は `pgx/v5` のプール。クエリは `sqlc` で生成。手書きの SQL 文字列の結合を禁止（lint）                                                                                                                                      | 必須 |
| 01-FR-08 | ユースケースは `tx.Run(ctx, func(ctx) error)` で1トランザクション。トランザクションの中で `SET LOCAL app.person_id` を設定する（SPEC-09 の RLS）                                                                              | 必須 |
| 01-FR-09 | マイグレーションは `goose` の SQL ファイル。起動時には適用せず、`hr migrate up` で適用する。本番の適用はデプロイの前段のジョブで行う                                                                                          | 必須 |
| 01-FR-10 | ジョブは `River`。キューは `default`・`files`（ウイルス検査・変換）・`notify`・`solver`・`pdf`。リトライは指数バックオフで最大10回、失敗したら `dead` にして管理画面に出す                                                    | 必須 |
| 01-FR-11 | アウトボックス: ドメインイベントを業務の更新と同じトランザクションで `outbox_events` に書き、ワーカーが購読者へ配る。少なくとも1回配信なので、購読者は `event_id` で冪等にする                                                | 必須 |
| 01-FR-12 | 設定は環境変数から読み、起動時に検証する。既存 `config.ts` の検査（弱い秘密、本番での開発用ログイン、許可ドメインの空など）をすべて移植し、満たさなければ起動しない                                                           | 必須 |
| 01-FR-13 | ログは `log/slog` の JSON。リクエスト ID・トレース ID・人の ID（ハッシュ）を付ける。個人情報の型は `slog.LogValuer` で伏せ字にする                                                                                            | 必須 |
| 01-FR-14 | OpenTelemetry でトレースとメトリクスを出す（HTTP、DB、ジョブ、外部呼び出し）。送り先は設定で切り替え、未設定なら出さない                                                                                                      | 推奨 |
| 01-FR-15 | `/healthz`（プロセスが生きている）と `/readyz`（DB に繋がり、マイグレーションが最新）を持つ                                                                                                                                   | 必須 |
| 01-FR-16 | SIGTERM で新しいリクエストを止め、処理中のリクエストとジョブを最大30秒待ってから終わる                                                                                                                                        | 必須 |
| 01-FR-17 | 時刻は `clock.Clock` から取り、テストで差し替えられる。ID は `idgen`（UUID v7）                                                                                                                                               | 必須 |
| 01-FR-18 | 暗号: `crypto` パッケージにエンベロープ暗号化（データ鍵を AES-256-GCM、データ鍵を主鍵で包む）を持つ。主鍵は用途ごとに分ける（`buddycom`・`totp`・`sensitive`・`files`）。主鍵は鍵 ID 付きで、複数を同時に持てる（更新のため） | 必須 |

## 5. データモデル

```sql
CREATE TABLE outbox_events (
  id           uuid PRIMARY KEY,
  topic        text NOT NULL,              -- 例: documents.submission.approved
  aggregate_id uuid NOT NULL,
  payload      jsonb NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  dispatched_at timestamptz
);
CREATE INDEX ON outbox_events (created_at) WHERE dispatched_at IS NULL;

CREATE TABLE settings (                   -- 既存の settings を引き継ぐ
  key   text PRIMARY KEY,
  value jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
```

River の表は River のマイグレーションで作る。

## 6. インターフェース（主なもの）

```go
package tx
type Runner interface { Run(ctx context.Context, fn func(ctx context.Context) error) error }

package outbox
type Publisher interface { Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error } // tx の中でだけ呼べる
type Subscriber interface { Topic() string; Handle(ctx context.Context, ev Event) error }

package crypto
type Envelope interface {
  Seal(ctx context.Context, purpose Purpose, plaintext []byte) ([]byte, error)
  Open(ctx context.Context, purpose Purpose, sealed []byte) ([]byte, error)
}
```

## 7. HTTP 層

ミドルウェアの順番（外から）:

1. リクエスト ID、復旧（panic を 500 に）、アクセスログ
2. セキュリティヘッダー（SPEC-19）
3. 応答の圧縮: `Accept-Encoding` に `zstd` があれば **Zstandard**（Baseline 2026-02）、なければ gzip。`Vary: Accept-Encoding` を付ける。Hono へ中継した応答も同じように圧縮する。中継では上流への `Accept-Encoding` を消し（Hono の `hono/compress` は段1で外す）、Ingress（Traefik）でも圧縮しない。圧縮は1か所だけで行う
4. 本文の上限（既定 1MB、エンドポイントごとに上書き）
5. `Sec-Fetch-Site` と `Origin` の検査（状態を変えるメソッド。SPEC-19 の 19-FR-20。違反報告の受け口 `/api/v1/reports` は除く）
6. レート制限（SPEC-19）
7. セッションの読み込み（SPEC-03）
8. OpenAPI の検証（要求）
9. 認可（SPEC-09）とステップアップ（SPEC-03）
10. ハンドラ

圧縮の決まり:

- 1KB 未満の応答、画像・PDF・ZIP など既に圧縮された形式、SSE・WebSocket（ストリーム）は圧縮しない。圧縮の部品は `http.Flusher` を通し、`text/event-stream` は素通しにする（今のマップの `/api/app/map/events` は SSE）。
- 秘密の値と、利用者が送った値の両方を含む応答は圧縮しない（BREACH 対策）。対象は OpenAPI の操作に `x-no-compress: true` で宣言し、宣言のある操作は圧縮の部品が素通しにする。最低限の対象: トークンの発行、OIDC のトークンエンドポイント、セッションの作成、TOTP の登録（シークレット）、リカバリーコードの発行、OIDC クライアントシークレットの発行。Hono へ中継する経路で同じ性質のものは経路表（02-FR-01）で同じ印を付ける。
- ビルドの成果物（Vite が出す JS・CSS、マップの JSON）は、ビルド時に `.zst`・`.gz` を作って配信し、要求ごとには圧縮しない。これは Go が SPA を配るようになってから（SPEC-02 §6 の段1b）。変種ごとに `ETag` を分ける。
- zstd の水準は API で 3、ビルドの成果物で 19。ウィンドウは 8MB 以下にする（ブラウザの上限）。

## 8. CI

| ジョブ   | 内容                                                                                                             |
| -------- | ---------------------------------------------------------------------------------------------------------------- |
| lint     | `golangci-lint`（staticcheck、gosec、errorlint、depguard、sqlclosecheck ほか）、`go-arch-lint`、ESLint、Prettier |
| generate | `sqlc generate`・`oapi-codegen`・`wire` を実行し、差分があれば失敗                                               |
| test     | `go test ./...`（テストごとに作る使い捨ての PostgreSQL データベース）、Vitest                                    |
| vuln     | `govulncheck`、`pnpm audit`、betterleaks                                                                         |
| build    | distroless のイメージ、SBOM（syft）、cosign で署名、来歴（attestation）                                          |
| e2e      | ステージングに対する Playwright（SPEC-17）                                                                       |

## 9. 非機能

| ID        | 要件                                                                      |
| --------- | ------------------------------------------------------------------------- |
| 01-NFR-01 | API の p95 応答時間 200ms 以下（一覧・詳細）。計測は k6（SPEC-19）        |
| 01-NFR-02 | イメージは 50MB 以下、非 root、読み取り専用のルートファイルシステムで動く |
| 01-NFR-03 | `go build` から起動まで 10 秒以内（k3s の再起動を速くする）               |

## 10. 受け入れ基準

- `domain` から `adapter` を import すると CI が失敗する。
- `x-authz` を消したオペレーションを入れると `generate` が失敗する。
- アウトボックスのワーカーを途中で止めて再開しても、購読者の処理が重複しない（冪等）。
- 設定の `AUTH_SECRET` が弱い、本番で開発用ログインが有効、のどちらでも起動しない。
- SIGTERM の後、処理中の要求が完了し、新しい要求は 503 になる。

## 11. 未決事項

- Wire と Fx の最終決定（計画書 §14-1）。この SPEC は Wire 前提。
- OpenTelemetry の送り先（自前の Grafana スタックか外部サービスか）。
