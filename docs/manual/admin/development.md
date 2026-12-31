# 開発・このマニュアルの更新

## ローカルで動かす

Go・pnpm・Docker が要ります。

```sh
pnpm install
docker compose up -d    # PostgreSQL・Mailpit・Gotenberg（PDF の変換）
make dev-setup          # .env.local・鍵・DB・Kosensai ID の登録（はじめだけ。何度実行しても安全）
pnpm dev:go             # KOS・Kosensai ID・POS をまとめて起動
```

| URL                     | 内容                                    |
| ----------------------- | --------------------------------------- |
| `http://localhost:3000` | KOS の画面（`/api` は Go の 3001 番へ） |
| `http://localhost:3002` | Kosensai ID                             |
| `http://localhost:3010` | POS の画面                              |
| `http://localhost:8025` | Mailpit（通知メールの確認）             |

POS のサーバーは `services/pos`（`pnpm dev:go:pos-api`。:3003）で、`pnpm dev:go` に含まれます。DB は KOS と共用します。

`password authentication failed` と出て起動しないときは、別のプロジェクトの PostgreSQL が 5432 番を使っていないかを `docker ps` で確かめてください。

### テストデータと人の切り替え

ログイン画面の「テストアカウントでログイン」で、メールなしでログインできます（`AUTH_DEV_LOGIN=true`・`NODE_ENV=development`・`AUTH_URL` がローカルホスト、の3条件をすべて満たすときだけ）。

```sh
pnpm db:seed:dev            # 開発用の人・団体・フォーム・提出を作る（何度実行しても増えない）
pnpm db:seed:dev --reset    # 「開発用」のものだけを消して作り直す
```

- 開発用ログインが有効な localhost の DB でだけ動きます。作った人と画面の URL は、実行した画面に出ます。
- ログインした後は、左下の「開発用: 名前」か `Alt+U` で、同じ画面のまま人を切り替えられます。本番の画面には入りません。

| 確かめたいこと                   | 人                   | フォーム                                 |
| -------------------------------- | -------------------- | ---------------------------------------- |
| 宣誓のチェックと確認             | 開発 代表者          | 開発用: 確認の途中の届                   |
| 記入済みの提出と、紙の様式の PDF | 開発 代表者          | 開発用: 高専祭模擬店販売願（食品・物品） |
| 書きかけの入力                   | 開発 模擬店2の代表者 | 開発用: 高専祭模擬店販売願（食品・物品） |
| 審査                             | 開発 審査担当        | 開発用: 調理届（確認と審査）             |

## 検査（make ci）

push とデプロイの前に、リポジトリのルートで `make ci` を流します。最後に `ci: all checks passed` と出れば合格です。失敗したものは `[FAIL]` と、ログの場所が出ます。

- **`generate` が失敗する**: `openapi.yaml` などを変えたのに、生成物（`api.gen.go`）が古いままです。`api.gen.go` は手で書き換えず、`services/system`（か `services/accounts`）で `make generate` を実行します。検査も失敗したときに作り直すので、差分を確かめてもう一度流せば通ります。
- KOS の `openapi.yaml` を変えたら、画面の型も作り直します（`pnpm --filter web gen:api` と `pnpm --filter @kosensai/pos-ui gen:api`）。この型のずれは `make ci` では見つかりません。

## このマニュアルを書き換える

マニュアルは VitePress で、`docs/manual/` にあります。Markdown を直すだけで反映されます。

```sh
pnpm --filter manual dev        # http://localhost:5173/manual/
pnpm --filter manual build      # docs/manual/.vitepress/dist に出力
```

| 場所                                | 内容                               |
| ----------------------------------- | ---------------------------------- |
| `docs/manual/guide/`                | 一般向け（スタッフ・団体・来場者） |
| `docs/manual/admin/`                | システム管理者向け                 |
| `docs/specs/`                       | 仕様書（`/manual/specs/` に出る）  |
| `docs/manual/images/`               | 画像                               |
| `docs/manual/.vitepress/config.mts` | ナビゲーションとサイドバー         |

書き方の方針:

- 実装済みのことだけを書く。作っていない機能は「まだありません」と書き、手順は書かない
- 環境変数を変えたら、`config.md` も直す（コードと食い違ったらコードが正）
- 秘密の値・本番のホスト内部の情報は書かない（`/manual/` はログインなしで読める）
- ページを足したら `.vitepress/config.mts` のサイドバーにも足す

仕様書（`docs/specs/`）は、コピーせずにそのまま `/manual/specs/` に出します。サイドバーは各ファイルの見出し（`# SPEC-01 …`）から自動で作ります。**仕様書もログインなしで読める**ので、秘密の値や、まだ直していない弱点は書かないでください。検索の結果には出ません。

ビルドの後処理 `scripts/externalize-inline-scripts.mjs` は、VitePress が埋め込むスクリプトを外部ファイルに出します（配信の CSP が埋め込みスクリプトを許さないため）。

## 配信される場所

`services/system/Dockerfile` が `web/dist/manual/` に置き、Go が `/manual/` で配ります（[デプロイ](deploy.md)）。CI では、マニュアルのビルドを確認します。
