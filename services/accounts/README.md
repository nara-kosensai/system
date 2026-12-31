# accounts（Kosensai ID）

Kosensai ID のログイン基盤です。KOS（services/system）とは別のプロセス・別の DB（`ACCOUNTS_DATABASE_URL`）で動きます。
設計は、リポジトリ直下の [KOSENSAI_ID_PLAN.md](../../KOSENSAI_ID_PLAN.md) を見てください。
設定の一覧は[管理者向けの設定](../../docs/manual/admin/config.md#accounts-kosensai-id-の設定)にあります。

## 中身

- `internal/identity`: 人・パスキー（WebAuthn）・Microsoft（Entra）・Google（OIDC）・GitHub（OAuth）の連携とログイン・登録チケット（KOS の招待）・セッション・二者承認・回復・休眠。メールのワンタイムコードは取りやめました
- `internal/totp`: 2段階認証（RFC 6238）と、リカバリーコード
- `internal/oidc`: OpenID Connect の Provider（認可コード + PKCE・PAR・private_key_jwt・リフレッシュの回転・DPoP・同意・
  resource・RP 起点のログアウトと Back-Channel Logout・署名鍵の更新・クライアントの管理（二者承認））。`/.well-known/openid-configuration`・`/oauth2/*`
- `internal/saml`: SAML の IdP（Buddycom）。SSO・メタデータ・署名鍵の更新・SP の管理（二者承認）・証明書の期限の通知
- `internal/buddycom`: Buddycom の利用の許可の写し（KOS が同期する。SAML の判定はこの表だけで行う。KOSENSAI_ID_PLAN.md §4）
- サービスどうしの呼び出し: `service` のクライアント（private_key_jwt）が `client_credentials` で token を取り、
  `/api/v1/internal/*` を呼ぶ。スコープは `accounts:account.provision`（KOS が人を作る・有効化・停止する）、
  `accounts:buddycom.sync`・`accounts:buddycom.read`。人の Cookie は使えない
- KOS とのつなぎ: KOS は OIDC の RP（first-party。`sub` は人の UUID）。アカウントの変化（作成・更新・停止・有効化・休眠・退会）は、
  `SYSTEM_EVENTS_URL` へ署名つきの JWT で送る（outbox で再送）
- 休眠（03-FR-72）: KOS が `PUT /api/v1/internal/accounts/retained` で「まだ使う」人の一覧を全体で送る（毎日。置き換え）。
  休眠は、有効な・管理者でない・一覧にない人を対象にし、一覧が 48 時間より古い、またはないときは何も変えない（`retained_list`）
- `internal/api`: OpenAPI（`api/openapi.yaml`）から生成したサーバー。すべての操作に `x-authz` が必要
- 登録チケット（signup ticket）: KOS が認証つきの PAR に `signup_ticket`（KOS のサービスの鍵で署名した JWT。15分以内・一度だけ）を付けると、Microsoft で初めて来た人の口座を作る根拠になります。形式は [KOS との契約](../../docs/specs/06-oidc-provider.md#kos-との契約)
- `internal/webui`: 人の画面（HTML と JavaScript・CSS を `go:embed` で埋め込む。ビルドはなし。`/api/v1` を呼ぶだけ）

- `internal/authz/port`: 認可の操作の一覧（`x-authz.action` はここにあるものだけ）
- `db/migrations`: goose のマイグレーション（実行ファイルに埋め込み）。`db/pii_columns.txt` は個人情報の分類

### 画面

| 経路                   | 役割                                                                                                                                               |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/login`               | ログイン。Microsoft（学校のアカウント）・Google・GitHub（連携している人だけ。有効な設定のものだけ）・パスキー。`next` は同じ画面の中の経路だけ通す |
| `/login/second-factor` | 2つ目の確認（認証アプリのコード・リカバリーコード）。`/login` から、2つ目の要素がある人だけが来る                                                  |
| `/consent?id=`         | アプリ（OIDC の RP）への同意。許可・拒否を `/api/v1/oauth2/consent` に送り、結果の URL へ進む（公式アプリには印を出す）                            |
| `/saml/continue?p=`    | SAML（Buddycom）の ID の選択。選んだ ID で応答を作り、接続先の ACS へ送る（このページだけ form-action を https: に広げる）                         |
| `/settings`            | ログインとセキュリティ（連携するアカウントの結び付け・解除、パスキーの追加・削除、認証アプリの登録・解除、ログアウト）                             |
| `/logged-out`          | ログアウトの後の案内                                                                                                                               |
| `/ui/*`                | 画面の JavaScript と CSS（`no-cache` と ETag。外部の CDN は使わない）                                                                              |

画面は CSP の `script-src 'self'` に従い、インラインのスクリプト・イベント属性・style 属性を使いません。
文言は利用者向けに短く、英語の problem の title・detail は見せずに、problem の種類で日本語を選びます（`assets/lib.js`）。
画面の検査は `go test ./internal/webui`（経路・ヘッダー・資産・id の一致）と、`test/lib.test.js`（vitest。戻り先の検査）です。

## 実行

```
accounts serve                  # HTTP（既定 :3002）
accounts migrate up|status      # DB のマイグレーション
accounts admin grant <email>    # 最初の管理者を作る（または既存の人を管理者にする）
accounts oidc client add ...    # OIDC のクライアントを作る（下の「初回の準備」）
accounts import-legacy --system-database-url=… [--dry-run]  # 旧 KOS（system の DB）から人・Microsoft・パスキーを移す（移行の日に1回。docs/manual/admin/migration.md）
```

## 初回の準備

本番の Kosensai ID を立てるときの順番です。どの手順も、秘密鍵は Kosensai ID に渡しません（公開鍵だけを渡します）。

1. **マイグレーションと最初の管理者**

   ```
   ACCOUNTS_DATABASE_URL=… accounts migrate up
   ACCOUNTS_DATABASE_URL=… accounts admin grant admin@example.jp
   ```

   `admin grant` は、まだいなければ、そのメールで有効な人を作ります（表示名はメールの @ より前）。管理者は、ログインのあとで 2 要素（パスキーなど）が必要です。

2. **KOS（RP）の鍵を作る**（KOS の `SYSTEM_OIDC_KEY` に入れる秘密鍵と、Kosensai ID に渡す公開鍵）

   ```
   openssl ecparam -name prime256v1 -genkey -noout | openssl pkcs8 -topk8 -nocrypt -out system-rp.pem
   ```

   公開鍵を JWK Set（`{"keys":[{"kty":"EC","crv":"P-256","alg":"ES256","use":"sig","kid":"…","x":"…","y":"…"}]}`）にして
   `system-rp.jwks.json` に書きます。`x`・`y` は公開鍵の座標（32バイトずつの base64url）です。
   **`kid` は KOS が作るものと同じにします。** KOS は `hr-` と、公開鍵（SPKI の DER）の SHA-256 の先頭 6 バイトの 16 進を使います。

   ```
   echo "hr-$(openssl pkey -in system-rp.pem -pubout -outform DER | openssl dgst -sha256 -binary | head -c 6 | xxd -p)"
   ```

3. **KOS の RP クライアントを登録する**（first-party・機密。PAR と private_key_jwt を使う。同意の画面に公式の印が出る）

   ```
   accounts oidc client add \
     --id hr-system --name "KOS" \
     --redirect https://system.nara-kosensai.com/api/v1/auth/callback \
     --post-logout https://system.nara-kosensai.com/ \
     --backchannel https://system.nara-kosensai.com/backchannel-logout \
     --jwks system-rp.jwks.json \
     --first-party --scope openid
   ```

   `--post-logout` は KOS のログアウトのあとに戻る URL、`--backchannel` は Back-Channel Logout（セッションの終了の通知）の送り先です。

4. **KOS の内部 API を呼ぶ service クライアントを登録する**（`client_credentials` + private_key_jwt）

   ```
   openssl ecparam -name prime256v1 -genkey -noout | openssl pkcs8 -topk8 -nocrypt -out system-service.pem
   # system-service.jwks.json は手順 2 と同じ作り方で作る
   accounts oidc client add \
     --id hr-service --name "KOS の内部 API" \
     --redirect https://system.nara-kosensai.com/api/v1/auth/callback \
     --jwks system-service.jwks.json --service \
     --scope accounts:account.provision --scope accounts:buddycom.sync --scope accounts:buddycom.read
   ```

   `--redirect` は、今の検査（domain）で service にも必須です。`client_credentials` では使いません（要確認。KOSENSAI_ID_PLAN.md の未決事項）。
   アクセストークンの有効期間は `--access-ttl`（既定 10 分。1 分〜10 分）です。

5. **両側の環境変数を設定して起動する**（一覧は[管理者向けの設定](../../docs/manual/admin/config.md#accounts-kosensai-id-の設定)）

   | 側                      | 主な変数                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
   | ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
   | Kosensai ID（accounts） | `ACCOUNTS_DATABASE_URL`・`ID_PUBLIC_ORIGIN=https://accounts.nara-kosensai.com`・`WEBAUTHN_RP_ID=nara-kosensai.com`・`AUTH_SECRET`・`ENC_KEYS_OIDC`・`ENC_KEYS_SAML`・`ENC_KEYS_TOTP`・`SYSTEM_OIDC_CLIENT_ID=hr-system`・`SYSTEM_EVENTS_URL=https://system.nara-kosensai.com/internal/account-events`・`ACCOUNTS_RETURN_ORIGINS=https://system.nara-kosensai.com`・外部アカウント（任意。両方そろったものだけ有効）: `GOOGLE_CLIENT_ID`・`GOOGLE_CLIENT_SECRET`・`GITHUB_CLIENT_ID`・`GITHUB_CLIENT_SECRET`（[設定](../../docs/manual/admin/auth.md#外部アカウントの設定)） |
   | KOS（system）           | `AUTH_URL=https://system.nara-kosensai.com`・`ACCOUNTS_ISSUER=https://accounts.nara-kosensai.com`・`ACCOUNTS_INTERNAL_URL`（同じ網の URL。末尾 `/api/v1`）・`SYSTEM_OIDC_CLIENT_ID=hr-system`・`SYSTEM_OIDC_KEY`（`system-rp.pem`）・`SYSTEM_SERVICE_CLIENT_ID=hr-service`・`SYSTEM_SERVICE_KEY`（`system-service.pem`）                                                                                                                                                                                                                                                    |

   `ID_PUBLIC_ORIGIN` は、登録したあとで変えると RP と Buddycom の登録をやり直すことになります。

## 開発

```
make gowork     # リポジトリ直下で一度だけ（go.work を作る）
make generate   # OpenAPI から生成（api/openapi.yaml を変えたとき。go generate を直接使わない）
make test       # TEST_DATABASE_URL が必要
```

### ローカルで Kosensai ID を起動する

KOS と一緒に、ログインまで試せます（PostgreSQL は `docker compose up -d` で起動済みとします）。

1. `make dev-setup`（一度だけ。リポジトリの直下で。中身は `scripts/dev-setup.sh`）
   - `go.work`（`make gowork`）と `.env.local` を用意します。`.env.local` には、**無いキーだけ**足します（既にある値は変えません）
   - 開発用ログインを有効にします（`ACCOUNTS_DEV_LOGIN=true`。開発モードの localhost だけで有効です）
   - 開発用の RP の鍵を `.dev/keys/` に作ります（`.gitignore` 済み。無いものだけ作ります。本番の鍵ではありません）
   - `accounts` の DB を作り、マイグレーションします。KOS の DB も移行し、人が空なら `pnpm db:seed` で開発用のデータを入れます
   - KOS の人を `accounts import-legacy` で移します（同じ ID で移るので、KOS のログインがそのまま通ります）
   - 開発用の管理者を作ります（`DEV_ADMIN_EMAIL`。既定は `admin1@example.test`。KOS の人のメールにしてください）
   - KOS の OIDC クライアント（`hr-system`・`hr-service`）を登録します（あればそのまま）
2. `pnpm dev:go`（KOS と Kosensai ID を並列に起動します。`dev:go:id` が :3002 で起動します）
3. <http://localhost:3000> を開き、「テストアカウントでログイン」から `DEV_ADMIN_EMAIL` でログインします
4. 2つ目の確認（認証アプリかパスキー）は任意です。`/settings` で登録できます（登録しなくても、一つの要素でログインできます）

注意:

- 開発（http）では、Kosensai ID の Cookie は `kid_session`・`kid_pre` になります（KOS の `hr_session` と、同じ `localhost` で名前が混ざらないため）。本番（https）の名前は変わりません
- パスキーの RP ID は `localhost`（`WEBAUTHN_RP_ID`）です。`127.0.0.1` では使えません
- `.env.local` の値は、`pnpm dev:go` が読みます。鍵を作り直すと、登録したクライアント（JWK Set）と食い違うので、`.dev/keys` を消すときは `accounts` の DB（`accounts`）も作り直してください
- Go のログは通常 WARN 以上だけ表示します。INFO を表示する場合は `.env.local` に `LOG_LEVEL=info` を設定してください

KOS と組み合わせた流れ（ログイン・ログアウト・Back-Channel Logout・停止・招待）は、`tests/e2e` で両方を実際に起動して確かめます（`TEST_DATABASE_URL` が必要）。
