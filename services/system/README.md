# services/system（Go のサーバー・KOS）

高専祭 統合運営プラットフォームの Go のサーバーです。仕様は [docs/specs](../docs/specs/README.md)、特に
[SPEC-01 Go 基盤](../docs/specs/01-platform.md) と [SPEC-02 移行](../docs/specs/02-migration.md) を見てください。

## 経路

| 経路                                              | 処理                                                      |
| ------------------------------------------------- | --------------------------------------------------------- |
| `/healthz`                                        | プロセスが生きているか                                    |
| `/readyz`                                         | DB とマイグレーションの状態                               |
| `/api/v1/*`                                       | OpenAPI から生成した API                                  |
| `/api/me`・`/api/app/*`・`/api/admin/*`（旧 URL） | 画面が使う。`/api/v1` の処理に読み替える（`legacy_*.go`） |
| それ以外（SPA・`/assets/*`・`/manual/`）          | `STATIC_DIR` があるとき                                   |

ログインは Kosensai ID（`services/accounts`）の RP として扱います。旧サーバー（Hono）は 2026-12-26 に削除しました。

得票数・カタログは `VOTES_API_URL`・`VOTES_API_TOKEN`・`VOTES_CANDIDATES_URL`（と任意の `VOTES_CATALOG_URL`）で取り込み先を設定します。

### SPA の配信

`STATIC_DIR`（例: `../web/dist`。コンテナでは `/web/dist`）を設定すると、Go が SPA を配ります。`pnpm build` は
`web/scripts/precompress.mjs` で `.zst`（水準19）・`.gz`（水準9）も作り、Go は `Accept-Encoding` に合わせてその変種を返します
（要求ごとには圧縮しない。変種ごとに `ETag` が違う）。`/assets/*` は1年の immutable、それ以外は `no-cache`。
未知のパスは `index.html`（`__SITE_URL__` は起動時に `AUTH_URL` のオリジンに置き換える）、`/assets/`・`/api/` の未知のパスは 404。

### CSP の違反報告（SPEC-19 の 19-FR-12）

すべての応答に `Reporting-Endpoints: csp="/api/v1/reports"` を付け、強制・Report-Only の両方の CSP に `report-to csp; report-uri /api/v1/reports`
を足しています。`POST /api/v1/reports` は認証なしで `application/reports+json`（Reporting API）と `application/csp-report` を受け、
CSP の違反だけを表 `csp_reports` に集計します（同じ違反は件数だけ増やす）。URL はクエリ・フラグメントを除き、`sample` は保存しません。
拡張機能が起こした違反・ほかのサイトの画面の報告は捨てます。本文 64KB・IP ごとに 60件/分まで。集計は最後の報告から90日で消えます。

### 応答の圧縮（SPEC-01 §7）

Go の1か所で圧縮します。`Accept-Encoding` に `zstd` があれば Zstandard（水準3・ウィンドウ 8MB 以下）、
なければ gzip。1KB 未満・画像などの圧縮済みの形式・SSE・WebSocket は素通しです。

秘密の値を本文で返す応答（BREACH 対策）は圧縮しません。Go の API は OpenAPI の操作に `x-no-compress: true` を書き、
旧 URL は `internal/app/server.go` の `noCompressPrefixes`（Buddycom のパスワード）に足します。

問題があれば `COMPRESS=off` で Go の圧縮を止められます。

### ID 基盤（SPEC-03）でできること

- パスキー（discoverable、UV 必須、attestation none）でのログイン・登録・名前の変更・削除。signCount の後退は要確認にしてログインを拒否
- Microsoft Entra ID（認可コード + PKCE、テナント・発行者・メールのドメインの検査、tid・oid の固定）。Entra のアプリの
  リダイレクト URI に `https://<ホスト>/api/v1/auth/microsoft/callback` を足す必要がある
- メールのワンタイムコード（6桁・10分・5回まで・登録の有無で応答を変えない。`SMTP_URL` があるときだけ）
- サーバー側のセッション（無操作12時間・最長14日、`__Host-hr_session`）、端末の一覧と個別のログアウト、管理者による停止・全セッションの失効
- 保証レベル: パスキーは単独で aal2。**管理者は aal2 が必要**で、満たすまではパスキーの登録など（`/settings/security`）しか使えない
- ステップアップ: OpenAPI の `x-step-up` で操作ごとに宣言（例: パスキーの削除・人の停止は15分以内の本人確認）
- 操作履歴 `audit_event`（ハッシュの連鎖、追記だけ）
- 既存の `users`・`user_identities` は、トリガーで `person`・`federated_identity` に同期する

2段階認証（認証アプリ・SPEC-05）の登録: `POST /api/v1/me/totp:begin`（QR と手入力のキー。SVG は作る）、`POST /api/v1/me/totp:confirm`（コードで確定し、リカバリーコード10個を一度だけ返す）、`DELETE /api/v1/me/totp` と `POST /api/v1/me/recovery-codes`（ステップアップが要る）。シークレットは `ENC_KEYS_TOTP` の鍵で封じる。ログインの2要素目と、登録・解除の通知（SPEC-12）はまだ。

### 模擬店のレジ（SPEC-21）の段1

`/api/v1/pos/*`（**POS の口**。`POS_PUBLIC_ORIGIN`・`POS_ADDR`。KOS の口では 404。段6b）: 店舗（作成は委員会）、担当者（店長・担当）、カテゴリ、商品、在庫の増減と記録、品切れの切り替え。
委員会はいまは管理者で、全店舗を店長と同じように操作でき、価格・商品の追加・モバイルオーダーの受付を固定できる（固定と価格の変更・遠隔の操作は操作履歴に残す）。
店舗の担当かどうかは `internal/pos` のサービスで確かめる（ReBAC ができるまで。担当でない人には 404）。設定と商品の変更は `If-Match: "<version>"` が必要で、違えば 412。
台帳（SPEC-10）がまだないので、担当者は委員会・店長が手で割り当てる。

段2: 注文（`POST /pos/shops/{shopId}/orders`。ID は端末で作り、再送は 200 で同じ注文）と調理の状態
（受付 → 調理中 → できあがり → 受け渡し済み、明細ごとの「できた」、1つ戻す）、取り消し（在庫を戻す。受け渡し済みは店長・理由必須で操作履歴）。
**支払いはアプリの外で管理する**ので、注文は支払いの状態を持たない。価格はメニューに出し、注文の金額（`total`）は日ごとの売上の集計に使う。
呼び出し番号は店舗・営業日（日本時間）ごとの通し番号から 1〜999。番号と在庫は店舗の行のロックの中で決める。

段3: リアルタイムと日ごとの集計。

- `GET /pos/shops/{shopId}/events`（担当）・`GET /pos/events`（委員会・全店舗）は SSE。変更と同じトランザクションで `pos_event` に記録し、
  `pg_notify('pos_events', …)` でコミットのときに全レプリカへ配る（`internal/pos/adapter/out/pg/hub.go` が LISTEN して購読者に配る）。
  種類は order・product・catalog・shop と、LISTEN をつなぎ直したときの resync。画面は通知を受けて一覧を取り直す。
  `Last-Event-ID` で1日分の取りこぼしを埋める（500件を超えたら resync）。1人あたり同時に10本まで。サーバーの停止で全購読を閉じる。
- `GET /pos/shops/{shopId}/sales?day=`（店長・委員会）: 営業日の商品ごとの販売数と売上、総売上高。取り消しを除いた注文の金額から数える
  （支払いはアプリの外。本格的な会計はしない）。`GET /pos/overview?day=`（委員会）: 全店舗の状態・待ちの件数・品切れの数・総売上高。

段4: モバイルオーダーとできあがりの Push（ログインなし。`/pos/public/*`）。

- `GET /pos/public/shops/{code}`: メニュー（価格・品切れ・受付の状態・待ちの件数・Push の公開鍵）。準備中の店舗は 404。
- `POST /pos/public/shops/{code}/orders`: 注文。`token`（注文を見る秘密の値）と `deviceId` は**端末で作る**乱数で、サーバーは SHA-256 のハッシュだけを持つ
  （再送は同じ `id` と `token` で 200）。1商品10個・合計20個、IP と端末ごとの頻度（10分で 40・6 回）、同じ端末の未受け取り3件まで。
  受付を止めている・待ちが上限なら 409 `pos-mobile-closed`（待ちが下がれば自動で再開）。委員会は `PUT /pos/mobile` で全店舗を止める。
- `GET /pos/public/orders/{token}`（と `/events` の SSE）: 進みと「前に N 組」。`/cancel` は調理の前だけ。担当は `POST /pos/shops/{shopId}/orders/cancel-stale` で
  30分たった未受け取りのモバイルの注文を一括で取り消す。トークンはアクセスログで伏せる。
- `POST /pos/public/orders/{token}/push`: Web Push の購読。できあがりで、アウトボックス（`pos.order.ready`）から VAPID で送る
  （`libs/go/platform/webpush`。標準ライブラリだけで RFC 8291 の暗号化。送り先は既知の Push サービスのホストだけ）。
  3分たっても受け取られなければもう一度だけ送り、受け渡し・取り消しから1日で購読を消す。本文は店名と番号だけ。
  `WEBPUSH_VAPID_PRIVATE_KEY`（base64url の32バイト）がなければ Push は使えない（`pushKey` を返さない）。鍵は `hr vapid-key` で作る。`WEBPUSH_SUBJECT` は連絡先（既定 `mailto:no-reply@nara-kosensai.com`）。

段5: 共用端末（レジ・キッチン・呼び出し表示のタブレット。ログインなし）。

- 店長が `POST /pos/shops/{shopId}/devices`（用途と名前）で6桁の登録コード（10分・1回限り）を出し、端末で `POST /pos/devices/pair` に入れると、
  店舗と用途に限った Cookie（`__Host-pos_device`、7日。POS の口の Cookie）を渡す。コードと Cookie の値はハッシュだけを持つ。コードの試行は IP ごとに10分で10回まで。
- 端末で使える操作は OpenAPI の `x-pos-device` で宣言する（レジ: メニュー・注文・品切れ・取り消し。キッチン: 一覧・調理の状態・品切れ。表示: 呼び出し表示 `GET /pos/shops/{shopId}/board` と SSE）。
  `AuthzMiddleware` がログインしていない要求の端末の Cookie を確かめ、サービスの `access` が店舗の一致と、商品・設定・売上を変えられないことを確かめる。
- 一覧・取り消し（`GET`・`DELETE /pos/shops/{shopId}/devices`）は店長・委員会、端末の自分の確認・登録の解除は `GET`・`DELETE /pos/device`。登録・取り消しは操作履歴に残す。

まだないもの: 招待、二人承認、ログインの方針の表（ロールごと）、TOTP のログインへの組み込み（05-FR-10〜14）、外部アカウントの連携（SPEC-04）、休眠の処理。

## 構成

```
cmd/hr/              サブコマンド: serve | migrate up|status|baseline | dev-seed | version
cmd/openapi-check/   x-authz のないオペレーションを見つける（go generate の最初に走る）
api/openapi.yaml     API の定義（oapi-codegen の strict server を生成）
db/migrations/       goose のマイグレーション（00001 は Drizzle 0000〜0017 をつないだ baseline）
libs/go/platform/  config, clock, idgen, crypto（エンベロープ暗号化）, db, tx（RLS 用の SET LOCAL）, outbox, httpx, lifecycle
internal/identity/   ID 基盤（domain: 要素・保証レベル・セッションの規則 / app: ユースケース / adapter: pg・web）
libs/go/audit/     操作履歴（ハッシュの連鎖。共通の部品）
internal/retention/  個人情報の自動消去（毎朝の消去口を動かす。共通の型は KOS のモジュールが実装）
internal/security/   CSP の違反報告の集計（domain: 報告の読み取りと正規化 / app / adapter: pg）
internal/totp/       2段階認証（domain: RFC 6238・リカバリーコード / app / adapter: pg）
internal/authz/      認可の方針（x-authz の action の表。SPEC-09 の最小の形）
internal/app/        Wire で全体を組み立てる（wire.go → wire_gen.go）
internal/archtest/   モジュール境界の検査（domain は標準ライブラリだけ、別モジュールは port 経由だけ。libs/go の部品はどこからでも）
```

業務のモジュールは `internal/<module>/{domain,app,adapter/in,adapter/out,port}` に置きます。

## 開発

```sh
# Go の作業場所を整える（リポジトリのルートで。go.work を作る。コミットしない）
make gowork

# DB（リポジトリのルートで）
docker compose up -d postgres

# Go は .env.local を自動では読まないので、hr を直接動かすシェルでは読み込んでおく
set -a; . ../../.env.local; set +a

go run ./cmd/hr migrate up

# サーバーと画面をまとめて起動する。Go にも ../../.env.local を読み込む
pnpm -w dev:go

make generate        # OpenAPI と Wire の生成物を作り直す（go generate を直接使わない。go.mod の toolchain で作る）
make test            # TEST_DATABASE_URL の DB に、テストごとの使い捨ての DB を作って試す
make vet
```

設定は環境変数から読みます（`libs/go/platform/config`）。本番（`NODE_ENV=production` か `APP_ENV=production`）では、
`AUTH_DEV_LOGIN`・`http://` の `AUTH_URL` などがあると起動しません。

## まだないもの（次の段で作る）

- River（ジョブキュー）: アウトボックスは今は同じプロセスの中で配っている。通知・ファイル検査を作るときに River を入れる
- sqlc: 業務のモジュール（SPEC-10 など）で入れる。ID 基盤は手書きの SQL（`internal/identity/adapter/out/pg`）
- OpenTelemetry（01-FR-14）、golangci-lint、SBOM・cosign の署名
