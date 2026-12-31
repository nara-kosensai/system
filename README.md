# Kosensai Online System（KOS）

高専祭の運営で、約100人のシフト調整を「希望収集 → 自動割り当て → 手動修正・確定 → 閲覧・印刷」まで一つのWebアプリで完結させるためのシステムです。

要件の詳細は [PLAN.md](PLAN.md)（要件定義書）を参照してください。

## 主な機能

**一般ユーザー**

- Microsoft アカウント（または登録済みメール宛のワンタイムコード）でログイン
- 初回ログイン時に、シフト希望の入力が必要な役職を確認（承認）
- 「入りたい」「入れる」「入れない」の希望入力（5分単位、締切前は何度でも修正可）
- 確定後の自分のシフト閲覧
- 組織図の閲覧（代表者・副代表者を最上位に、部門ごとに幹部と一般役職を分けて表示。メールアドレスは出さない）

**管理者**

- ユーザー管理（個別登録・編集・削除、CSV一括取込、所属部門・総勤務時間の設定）
- 組織の代表者と副代表者の設定（組織図の最上位に表示）
- 所属ごとの役職の区分（一般／幹部）。幹部には、部門ごとに任意のポジション（部長など）を付けられる。幹部もシフト割り当て・希望入力・勤務時間（目標／上限）の管理対象
- 部門・シフト枠の設定（枠の自動生成と個別編集、最低／最大人数）
- 希望入力の受付期間設定、入力状況（未入力者）の確認
- 自動割り当ての実行（整数計画 / HiGHS）、不足枠の一覧表示、手動修正・固定
- シフトの確定、印刷画面、操作履歴

部門は 総務部／企画部／模擬店部／デコレ部／展示部／放送部 の6つです。

## 技術構成

| 領域         | 使用技術                                                                                    |
| ------------ | ------------------------------------------------------------------------------------------- |
| サーバー     | Go（`services/system`・`services/accounts`・`services/pos`）。API は OpenAPI の定義から生成 |
| フロント     | React 19 + React Router 7 + Vite（SPA）、Tailwind CSS 4、Radix UI                           |
| 認証         | Kosensai ID（`services/accounts`）の OpenID Connect。手元では開発用ログイン                 |
| DB           | PostgreSQL 17。マイグレーションは goose                                                     |
| 自動割り当て | HiGHS                                                                                       |
| テスト・品質 | `go test`、Vitest、ESLint、Prettier、`tsc --noEmit`                                         |

## ディレクトリ構成

```
.
├── services/
│   ├── system/          # KOS のサーバー（Go）。DB のマイグレーションは db/migrations/
│   ├── accounts/        # Kosensai ID のサーバー（Go）
│   └── pos/             # 模擬店のレジ（POS）のサーバー（Go）
├── libs/go/             # サーバーで共通の部品
├── packages/            # Kosensai ID・POS の画面、共通の部品
├── web/                 # KOS の画面（Vite + React）
│   └── src/routes/      # 画面（希望入力、自分のシフト、管理画面など）
├── docker-compose.yml   # PostgreSQL と Mailpit（ローカル用）
├── .env.example         # 環境変数のひな形
└── PLAN.md              # 要件定義書
```

## ローカル開発のはじめ方

### 前提

- Node.js 22 以上
- Go（版は `services/system/go.mod`）
- pnpm
- Docker（PostgreSQL と Mailpit の起動用）

### 手順

```bash
# 1. 依存関係のインストール
pnpm install

# 2. PostgreSQL と Mailpit を起動
docker compose up -d

# 3. 環境変数・鍵・Kosensai ID の DB を用意（一度だけ。何度実行しても安全）
make gowork
make dev-setup

# 4. マイグレーションとテストアカウント（管理者・一般ユーザー・部門・持ち場）
pnpm db:migrate
pnpm db:seed

# 5. サーバーと画面をまとめて起動
pnpm dev
```

起動後、<http://localhost:3000> を開きます。

| URL                     | 内容                                                  |
| ----------------------- | ----------------------------------------------------- |
| <http://localhost:3000> | Web（Vite 開発サーバー。`/api` は 3001 番へプロキシ） |
| <http://localhost:3001> | API サーバー（Go）                                    |
| <http://localhost:8025> | Mailpit（ワンタイムコードのメール確認）               |

### Kosensai ID と一緒に起動する（ログインを試す）

ログインは Kosensai ID（`services/accounts`。:3002）が持ちます。KOS と一緒に、開発用のテストアカウントでログインまで試せます。

```bash
docker compose up -d   # PostgreSQL と Mailpit
make dev-setup         # 一度だけ（何度実行しても安全）
pnpm dev               # KOS（:3000・:3001）・Kosensai ID（:3002）・POS（:3010 の UI、services/pos の API は :3003）をまとめて起動
```

<http://localhost:3000> を開き、「テストアカウントでログイン」から `DEV_ADMIN_EMAIL`（既定は `admin1@example.test`）でログインします。`make dev-setup` が、Kosensai ID の DB・開発用ログイン・鍵（`.dev/keys`）・KOS との OIDC の登録・開発用の管理者を準備します。管理者は 2 つ目の要素（認証アプリかパスキー）を `/settings` で登録するまで、ほかの操作ができません。

詳しくは [services/accounts/README.md](services/accounts/README.md#ローカルで-kosensai-id-を起動する) を見てください。

模擬店のレジ（POS）を試すには、`make dev-setup` のあとに `pnpm db:seed:pos` を実行します（`scripts/dev-seed-pos.sh`。何度実行しても安全）。店舗 `dev-shop`（営業中）と商品 2 つを作り、担当（店長）を `single@example.test` にします。`http://localhost:3010/` を開くと、テストアカウントでログインして店舗のレジに入れます。来場者の画面は `http://localhost:3010/m/dev-shop` です。

### 開発用ログイン

ローカルでは Microsoft アカウントを使わず、ログイン画面の「テストアカウントでログイン」から、`db:seed` で投入されたアカウントを選んでログインします（パスワード不要）。

テストアカウントには、管理者（2人）、一般ユーザー（単一部門／複数部門掛け持ち）、初回ログイン未確認のユーザー、希望入力が不要な役職のみのユーザー、未登録ユーザー（拒否確認用）が含まれます。

開発用ログインは、次の条件をすべて満たす場合にのみ有効になります。

- `AUTH_DEV_LOGIN=true`
- `NODE_ENV`（か `APP_ENV`）が `development`
- `AUTH_URL` がローカルホスト

ステージング（`APP_ENV=staging`）でも使えます（[デプロイ](docs/manual/admin/deploy.md#ステージング)）。

> **注意:** 本番の Secret や環境変数には `AUTH_DEV_LOGIN` を絶対に設定しないでください。

開発中は、画面の左下の「開発用: 名前」を押すか `Alt+U` で、人の切り替えバーを開けます。名前・役割・メールで絞り込み、選ぶとその人でログインし直します（直近の3人は上に出ます。本番では読み込まれません）。

決まったテストデータ（人・団体・様式・提出の状態）は `pnpm db:seed:dev` で作れます。何度実行しても安全で、`pnpm db:seed:dev -- --reset` は作った「開発用」のものだけを消して作り直します。開発用ログインが有効な localhost の DB（とステージング）にだけ書き、それ以外は何もせずに止まります。

## 環境変数

[.env.example](.env.example) を `.env.local` にコピーして使います。

| 変数               | 説明                                                                                                             |
| ------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`     | PostgreSQL への接続文字列                                                                                        |
| `AUTH_SECRET`      | Kosensai ID の秘密の値。本番は32文字以上のランダムな値（`openssl rand -base64 32`）。KOS は使わない              |
| `BUDDYCOM_ENC_KEY` | Buddycom パスワードの暗号鍵（32バイトを base64 にしたもの。`openssl rand -base64 32`）。未設定だと配布機能は無効 |
| `AUTH_URL`         | アプリの公開URL（ローカルは `http://localhost:3000`）                                                            |
| `AUTH_DEV_LOGIN`   | 開発用ログインの有効化（ローカル専用）                                                                           |
| `SMTP_URL`         | ワンタイムコード送信用 SMTP（ローカルは Mailpit）                                                                |
| `PORT`             | API サーバーのポート（既定 `3001`）                                                                              |

## スクリプト

| コマンド                            | 内容                                                                              |
| ----------------------------------- | --------------------------------------------------------------------------------- |
| `pnpm dev`                          | KOS・Kosensai ID・POS のサーバーと画面をまとめて起動（`pnpm dev:go` と同じ）      |
| `pnpm dev:web`                      | KOS の画面だけ起動                                                                |
| `pnpm dev:go:pos-api`               | POS のサーバー（services/pos。:3003）。`pnpm dev:go` に含まれる                   |
| `pnpm dev:go:pos`                   | POS の UI（Vite。:3010。`/api` は POS のサーバー :3003 へ中継）                   |
| `pnpm build`                        | KOS の画面をビルド                                                                |
| `pnpm lint`                         | ESLint                                                                            |
| `pnpm format` / `pnpm format:check` | Prettier による整形／チェック                                                     |
| `pnpm typecheck`                    | 全ワークスペースの型チェック                                                      |
| `pnpm test`                         | Vitest を一括実行（変更がなければ前の結果を出す）                                 |
| `pnpm test:watch`                   | Vitest をウォッチモードで実行                                                     |
| `pnpm test:coverage`                | カバレッジ付きでテスト                                                            |
| `pnpm db:migrate`                   | マイグレーション適用                                                              |
| `pnpm db:seed`                      | テストアカウントの投入                                                            |
| `pnpm gen:licenses`                 | 設定の Copyright ページ用のライセンス一覧（`web/public/licenses.json`）を作り直す |

依存（package.json や go.mod）を変えたら `pnpm gen:licenses` で `web/public/licenses.json` を作り直し、生成されたファイルをコミットします。このファイルは誰でも読めるので、サーバー側のライブラリは Go の本体だけを載せます（載せないものも、AGPL の検査はします）。AGPL のライブラリが見つかると止まり、ファイルは書き換えません。

`pnpm dev` の前に、`make gowork`（リポジトリのルートで go.work を作る）とマイグレーションが必要です（[services/system/README.md](services/system/README.md#開発)）。POS のサーバー（`services/pos`）は別のプロセスで、DB は KOS と共用します。表の移行は `services/system` が持つので、POS は移行を流しません。

web の画面の文は、新しく作る画面もすべて `web/src/lib/texts.ts`（POS は `packages/pos-ui/src/lib/texts.ts`）に足します。古い画面に直接書いてある文は、直すときに移します。画面の文を確かめる試験は、文を試験に直接書かず、このファイルから使います。文を直すときは、このファイルだけを直します。

Go の DB のテストは実際の PostgreSQL を使います。`scripts/with-test-db.sh` が使い捨ての PostgreSQL を Docker で立て、テストごとに DB を作って消します（`make ci` に含まれます）。

スキーマを変更するときは、`services/system/db/migrations/` に連番の SQL（goose）を足し、`pnpm db:migrate` で適用します。

## アクティベート（アカウントの有効化）

登録したアカウントは、**最初から有効**で、すぐにログインできます。ログインを止めたい人だけ、「ユーザー」の個人のページの「詳細設定」で変えます（一覧は ✓・✗ の表示と絞り込みだけ）。

- **即時 / 日時の予約 / 停止:** 「今すぐ」はその場で有効になります。「日時を予約」は、その日時になると有効になります（それまではログインできません）。「解除」でログインできなくなり、ログイン中の人も使えなくなります。
- **個人だけの設定:** 部門の単位の設定はやめました。以前の部門の設定は、マイグレーション（`00109`）で各メンバーの個人の設定に移しています（ログインできる人は変わりません）。
- **管理者:** 常に有効です（設定に関係なく、ロックアウトされません）。
- **新しく登録した人:** 管理画面や CSV で登録した人は、登録した時点で有効です。CSV で既存の人を更新しても、有効・無効は変わりません。
- 変更は操作履歴に残ります。

## 操作履歴の見え方

管理者は、**自分が管理者になった日時以降**の操作履歴だけ見られます。管理者になる前の履歴は見られません（管理者でなくなって、もう一度管理者になった場合は、そのときからです）。

- 管理者にした日時は `users.admin_since` に持ちます。管理画面のユーザー編集・CSV 取込で管理者にすると記録されます。
- マイグレーション（`0009`）では、今の管理者について、操作履歴に「管理者にした」記録があればその日時から、記録がない人（最初から管理者の人）はすべての履歴を見られるようにしています。

## Buddycom の配布

メンバーに Buddycom のログインIDと初期パスワードを届ける機能です（設計は [RENEWAL_PLAN.md](RENEWAL_PLAN.md) の §2）。

- **鍵:** `BUDDYCOM_ENC_KEY`（`openssl rand -base64 32`）。パスワードは AES-256-GCM で暗号化して保存します。未設定だとこの機能は無効です。本番は k3s の Secret に、ローカルとは別の鍵を置きます。鍵を失うと保存したパスワードは読めません（CSV を取り込み直します）。
- **取込:** 管理画面「Buddycom > ログイン情報」で、Buddycom の一括登録 CSV を選ぶ → 確認画面（対応するユーザー・対象外・見つからない学籍番号・メールの食い違い）→「取り込む」。CSV にあるアカウントは追加・更新し、CSV にない既存のアカウントは残します。教員・共用アカウントは保存しません。CSV はリポジトリに置きません（`buddycom*.csv` は `.gitignore` 済み）。
- **配布期間:** 管理画面「Buddycom > 配布期間」で、全体と部門ごとに開始・終了を決めます。部門に設定がなければ全体を引き継ぎます。期間に入った部門のメンバーだけ、ホームにカードが出ます。
- **ローカルで試す:** `pnpm db:seed` のあと、ユーザー `i10001@nara.kosen-ac.jp`（Buddycom あり）・`i10003@…`（なし）でログインできます。管理者で [scripts/buddycom/sample-import.csv](scripts/buddycom/sample-import.csv)（架空のデータ）を取り込み、全体の配布期間を今を含む範囲にすると、カードが出ます。
- **本番での確認:** 配布を始める前に、別のユーザーで他人の分が取れないことを確かめてください。

## 自動割り当ての概要

ユーザー × シフト枠の 0/1 変数による整数計画を HiGHS で解きます。

- **ハード制約:** 「入れない」時間帯に割り当てない／同一時間帯の重複割り当てなし／枠の最大人数を超えない／登録された部門の枠のみ
- **ソフト制約（ペナルティ）:** 最低人数の充足、総勤務時間を目標に近づける（上限超過は大きなペナルティ）、「入りたい」の優先、負担の偏りの軽減
- 人数不足などで解けない枠があっても停止せず、不足枠として一覧表示します。
- 手動で固定した割り当ては、再実行時も固定値として扱われます。

## 本番環境

- 公開URL: `https://hr.nara-kosensai.com`（VPS 上の k3s、Traefik Ingress + cert-manager）
- Microsoft Entra ID のリダイレクトURI: `https://hr.nara-kosensai.com/api/auth/callback/microsoft-entra-id`
- サーバーは API とビルド済み SPA の静的配信を1プロセスで担当します。
- 認可はすべてサーバー側で判定します（ログイン可否はメール事前登録とテナントID許可リストで検証）。

デプロイ前に `pnpm build` が通ることを確認してください。

## 開発の流れ

1. ブランチで作業し、コミット前に `pnpm lint` / `pnpm format:check` / `pnpm typecheck` / `pnpm test` を通す（まとめて確かめるなら `make ci`。下の「make ci」を参照）
2. 要件の変更は [PLAN.md](PLAN.md) に反映する

### make ci（CI と同じ検査）

`make ci` は CI（`.github/workflows/ci.yml`）と同じ検査をローカルで流します。Go（gofmt・vet・生成物の検査・`go test`・govulncheck・gosec）、web（`pnpm audit`・lint・typecheck・Vitest・マニュアルと Storybook のビルド）、betterleaks です。PostgreSQL は、使い捨てのものを Docker で自動で起動し、終わったら消します（`scripts/with-test-db.sh`）。`TEST_DATABASE_URL` を指定すると、その DB を使います。

自動割り当ての試験には HiGHS の実行ファイルが要ります。`make ci` は、`services/system/.bin/highs` がなければ `scripts/build-highs.sh` で作ります（Docker を使う。初回は数分）。開発中に自動割り当てを動かすときは、`HIGHS_PATH` にこのファイルを指定します。

- 最初に描画の試験（Vitest）だけを流し、終わってから残りの検査を並列に流します（描画を待つ試験は、負荷が高いと待ちが切れて落ちるからです。待ちの上限は `web/src/test/setup.ts` の `asyncUtilTimeout`）。失敗したものは `[FAIL] <名前>` と末尾のログを出し、残りの検査も最後まで流してから非0で終わります。全部通ったときだけ `ci: all checks passed` と出ます。全文のログは `/tmp/hr-ci-logs/` にあります。
- 生成物（OpenAPI・Wire）の検査は、作り直す前と後を比べます。古いままなら失敗しますが、そのとき作り直すので、差分を確かめてもう一度実行すれば通ります。`openapi.yaml` を直したら `services/system`（か `services/pos`・`services/accounts`）で `make generate` を実行してください。生成物を手で書き換えないでください。
- `go test` は Go のキャッシュを使い、変更のないモジュールは再実行しません。毎回すべてを流すには `make ci CI_FRESH=1` と指定します（`tests/e2e` は、サービスのバイナリを作り直すため常に `-count=1` で流します）。
- `pnpm test` は [Vite+](https://viteplus.dev/) の `vp test`（中身は Vitest）を `vp run` で動かし、成功した結果をキャッシュします（設定は `vite.config.ts`、保存先は `node_modules/.vite/task-cache`）。試験が読んだファイル・引数・`TZ` のどれも変わっていなければ、流さずに前の結果を出します。`make ci CI_FRESH=1` はこのキャッシュも使いません。手で流し直すには `pnpm exec vp run --no-cache test:unit`、キャッシュを消すには `pnpm exec vp cache clean` を使います。`vite-plus` を上げるときは、ルートの `package.json` の `vite`（`@voidzero-dev/vite-plus-core`）も同じ組の版に上げます（ずれると Vitest が二重に入り、試験が落ちます）。
- 同時に流す数は `CI_JOBS` で絞れます（例: `make ci CI_JOBS=4`）。PostgreSQL の既定の `max_connections`（100）が足りず `too many clients` が出るときに使います。Vitest の並列数は `CI_WEB_TEST_WORKERS`（既定 4）です。
