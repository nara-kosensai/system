# 環境変数・設定

設定は環境変数から読み、起動時に検証します（KOS は `libs/go/platform/config`、Kosensai ID は `services/accounts/internal/config`）。誤りはまとめて表示して**起動を止めます**。ローカルは `.env.example` を `.env.local` にコピーして使います。

KOS（`system`）と Kosensai ID（`accounts`）は別のプロセスで、設定も別々です。Kosensai ID の設定は、[最後の節](#accounts-kosensai-id-の設定)にまとめています。

## 基本（KOS）

| 変数                       | 既定              | 説明                                                                                                                                        |
| -------------------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`             | （必須）          | KOS の PostgreSQL への接続文字列（Kosensai ID の DB とは別）                                                                                |
| `APP_ENV` / `NODE_ENV`     | `development`     | `production` のとき、下の本番の検査が働く（`APP_ENV` が優先）。`staging` は[ステージング](deploy.md#ステージング)                           |
| `ADDR` / `PORT`            | `:3001`           | Go が待ち受けるアドレス                                                                                                                     |
| `AUTH_URL`                 | —                 | KOS の公開 URL（本番は `https://` 必須）。ログインの戻り先・Cookie の Secure の元になる                                                     |
| `ACCOUNTS_ISSUER`          | —                 | Kosensai ID（accounts）の公開の origin（`https://accounts.nara-kosensai.com`）。OIDC の発行者。空なら連携しない（開発・試験）               |
| `ACCOUNTS_INTERNAL_URL`    | `ACCOUNTS_ISSUER` | KOS から Kosensai ID の内部 API（`/api/v1/internal/accounts/…`）を呼ぶ URL。同じ網の中の URL でよい。末尾は `/api/v1`                       |
| `SYSTEM_OIDC_CLIENT_ID`    | —                 | Kosensai ID に登録した KOS の RP クライアントの ID（first-party・confidential・private_key_jwt）                                            |
| `SYSTEM_OIDC_KEY`          | —                 | RP の秘密鍵（PEM。ES256 の PKCS8 か SEC1）。private_key_jwt の署名に使う。公開鍵は Kosensai ID の登録に渡す                                 |
| `SYSTEM_SERVICE_CLIENT_ID` | —                 | KOS がサービスとして Kosensai ID を呼ぶときのクライアント ID（`service=true`、スコープ `accounts:account.provision`）                       |
| `SYSTEM_SERVICE_KEY`       | —                 | サービスの秘密鍵（PEM・ES256）。client_credentials の private_key_jwt に使う                                                                |
| `SHUTDOWN_TIMEOUT`         | `30s`             | 停止時に処理中の要求を待つ時間                                                                                                              |
| `BODY_LIMIT_BYTES`         | `1048576`         | 要求本文の上限                                                                                                                              |
| `TRUST_PROXY`              | `0`               | `X-Forwarded-For` を信用する前段プロキシの段数。Ingress の後ろなら `1`                                                                      |
| `COMPRESS`                 | 有効              | `off` で応答の圧縮（zstd／gzip）を止める                                                                                                    |
| `STATIC_DIR`               | 空                | ビルド済み SPA（`web/dist`）。設定すると SPA とマニュアルを配る。イメージでは設定済み                                                       |
| `GOTENBERG_URL`            | 空                | PDF の変換（Gotenberg）の宛先。空なら PDF は作れない（[PDF の変換](files.md#pdf-の変換gotenberg)）                                          |
| `HIGHS_PATH`               | 空                | 自動割り当てのソルバー（HiGHS）の実行ファイル。イメージでは設定済み。空なら自動割り当ては失敗する。手元では `scripts/build-highs.sh` で作る |
| `DB_APP_ROLE`              | 空                | アプリが使う DB の役割（本番は `hr_app`）。行レベルセキュリティを効かせる                                                                   |

## ログイン（KOS。[詳しくは認証](auth.md)）

| 変数                     | 説明                                                                                                     |
| ------------------------ | -------------------------------------------------------------------------------------------------------- |
| `AUTH_DEV_LOGIN`         | 開発用ログイン。手元の開発とステージングだけで使う。**本番では設定しない**（設定すると本番は起動しない） |
| `SMTP_URL` / `MAIL_FROM` | KOS が送る通知メールの送信先（`smtp://user:pass@host:587`）と差出人。`SMTP_URL` 未設定なら送らない       |

ログインの手段（Microsoft・Google・GitHub・パスキー・2つ目の確認）は Kosensai ID が持ちます。KOS の画面の「ログインとセキュリティ」は、Kosensai ID への案内だけです（`VITE_ACCOUNTS_URL` でビルド時の URL を変えられます）。

### ログインの提供元（Kosensai ID か、Microsoft Entra ID か）

`AUTH_PROVIDER` で、KOS と POS のログインの提供元を選びます。**KOS と POS は必ず同じ値にします**（どちらのプロセスも同じ変数を読みます）。`entra` のときは、Kosensai ID（accounts）を使わず、学校の Microsoft アカウントで直接ログインします。

| 変数                                | 既定                                | 説明                                                                                                                                               |
| ----------------------------------- | ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `AUTH_PROVIDER`                     | `accounts`                          | `accounts`（Kosensai ID）か `entra`（Microsoft Entra ID に直結）。ほかの値では起動しない                                                           |
| `AUTH_MICROSOFT_ENTRA_ID_ID`        | —                                   | `entra` で必須。アプリの登録のアプリケーション（クライアント）ID                                                                                   |
| `AUTH_MICROSOFT_ENTRA_ID_SECRET`    | —                                   | `entra` で必須。クライアントシークレット。期限が切れると全員がログインできなくなるので、期限の前に替える                                           |
| `AUTH_MICROSOFT_ENTRA_ID_AUTHORITY` | `https://login.microsoftonline.com` | 認可サーバー。ふつうは設定しない                                                                                                                   |
| `ALLOWED_TENANT_IDS`                | —                                   | `entra` で必須。学校のテナント ID を1つだけ（`72fe835d-5e95-4512-8ae0-a7b38af25fc8`）。ID トークンの `tid` と `iss` がこれと一致しなければ拒否する |
| `ALLOWED_EMAIL_DOMAINS`             | —                                   | `entra` で必須。許可するメールのドメイン（`nara-k.ac.jp,nara.kosen-ac.jp`。カンマ区切り）。完全一致で、サブドメインは含まない                      |

`entra` のとき、`ACCOUNTS_ISSUER`・`SYSTEM_OIDC_*`・`SYSTEM_SERVICE_*`・`POS_OIDC_*` は使いません。Entra のアプリの登録では、ID トークンの任意の要求に `email` と `auth_time` を足します。`auth_time` がないと、ログインはできますが、重い操作の前の再認証が失敗します。ログインできない理由は、KOS・POS のログの `auth: entra id token` に出ます。

## POS（模擬店のレジ）

POS は `services/pos`（別のプロセス・別のイメージ `hr-pos`）で動きます。DB は KOS（`DATABASE_URL`）と共用します。手順は [模擬店のレジ（POS）の設定](pos.md)。

KOS（`hr-system`）が読むのは、次の1つだけです。

| 変数                | 既定 | 説明                                                                                                                                                           |
| ------------------- | ---- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `POS_PUBLIC_ORIGIN` | 空   | POS の公開の origin（`https://pos.nara-kosensai.com`）。KOS の画面の「レジを開く」のリンクに使う。KOS の `AUTH_URL` と違う origin であること。本番では設定する |

`services/pos`（`hr-pos`）が読む変数は次のとおりです。`hr-pos` の Pod に設定します。

| 変数                                                                             | 既定       | 説明                                                                                                                                                             |
| -------------------------------------------------------------------------------- | ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`                                                                   | （必須）   | KOS と同じ PostgreSQL（同じ DB）                                                                                                                                 |
| `DB_APP_ROLE`                                                                    | 空         | アプリが使う DB の役割（本番は `hr_app`）。KOS と同じ                                                                                                            |
| `POS_PUBLIC_ORIGIN`                                                              | 空         | POS の公開の origin（`https://pos.nara-kosensai.com`）。**本番では必須**。KOS の `AUTH_URL` と違う origin であること                                             |
| `POS_ADDR`                                                                       | `:3003`    | POS の待ち受け先                                                                                                                                                 |
| `POS_OIDC_CLIENT_ID`                                                             | `pos`      | Kosensai ID に登録した POS の RP のクライアント ID                                                                                                               |
| `POS_OIDC_KEY`                                                                   | —          | POS の RP の秘密鍵（PEM。ES256）。**本番では必須**。公開鍵は Kosensai ID の登録に渡す                                                                            |
| `POS_STATIC_DIR`                                                                 | 空         | POS の SPA（`packages/pos-ui` のビルド）。イメージでは `/pos/dist`。空なら SPA は配らず、API と認証だけ動く                                                      |
| `AUTH_URL`                                                                       | —          | KOS の公開 URL。POS の origin と違うことを起動時に検査する                                                                                                       |
| `ACCOUNTS_ISSUER`                                                                | —          | Kosensai ID の公開の origin。POS のログインに使う（必須）                                                                                                        |
| `WEBPUSH_VAPID_PRIVATE_KEY` / `WEBPUSH_SUBJECT`                                  | 空         | モバイルのできあがりの通知（Web Push）の鍵と連絡先。KOS と同じ値を使う（[POS の設定の Web Push](pos.md#web-push-の鍵)）                                          |
| `AUTH_DEV_LOGIN`                                                                 | —          | テストアカウントを選ぶだけのログイン。`APP_ENV=staging` のときだけ働く（[ステージング](deploy.md#ステージング)）。**本番では設定しない**（設定すると起動しない） |
| `APP_ENV` / `TRUST_PROXY` / `COMPRESS` / `BODY_LIMIT_BYTES` / `SHUTDOWN_TIMEOUT` | KOS と同じ | 本番の検査・前段のプロキシ・応答の圧縮・要求本文の上限・停止の猶予。意味は KOS と同じ                                                                            |

## 添付ファイル（R2・配信の口。[詳しくは添付ファイルの設定](files.md)）

| 変数                                        | 既定                                   | 説明                                                                                                                                                     |
| ------------------------------------------- | -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `R2_ENDPOINT`                               | 空                                     | R2 のエンドポイント（`https://<アカウント ID>.r2.cloudflarestorage.com`）。`R2_*` の四つは**すべて設定かすべて空**                                       |
| `R2_BUCKET`                                 | 空                                     | 非公開のバケット名                                                                                                                                       |
| `R2_ACCESS_KEY_ID` / `R2_SECRET_ACCESS_KEY` | 空                                     | そのバケットだけに Object Read & Write を持つ API トークン                                                                                               |
| `FILES_PUBLIC_ORIGIN`                       | 空                                     | 配信の口の origin（`https://files.nara-kosensai.com`）。空なら配信は KOS の口から。`AUTH_URL` と違う origin                                              |
| `FILES_ADDR`                                | `:3004`                                | 配信の口の待ち受け先。`ADDR`・`POS_ADDR` と違うこと                                                                                                      |
| `FILES_URL_KEY`                             | 空                                     | 配信の URL の署名鍵（32 バイトの base64）。`FILES_PUBLIC_ORIGIN` があれば**必須**                                                                        |
| `MCP_REDIRECT_URIS`                         | claude.ai と claude.com の認可の戻り先 | AI アプリ（MCP）の認可の戻り先（カンマ区切りの `https://`。完全に一致したものだけ許す。`http://localhost`・`http://127.0.0.1` のループバックは別に許す） |

## ステージングに入れる人（Cloudflare Access。[詳しくはステージングに入れる人](staging-access.md)）

次の三つは**すべて設定かすべて空**です。空なら、画面には「まだ使えません」と出ます。

| 変数                      | 既定 | 説明                                                           |
| ------------------------- | ---- | -------------------------------------------------------------- |
| `STAGING_ACCESS_GROUPS`   | 空   | 画面に出すグループ。`名前=Rule group の UUID` をカンマで区切る |
| `CLOUDFLARE_ACCOUNT_ID`   | 空   | Cloudflare のアカウント ID（32文字の16進数）                   |
| `CLOUDFLARE_ACCESS_TOKEN` | 空   | Rule group を読み書きする API トークン（秘密）                 |

## 暗号鍵（KOS）

| 変数                                                                              | 用途                                                                                                                                                                                                           |
| --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ENC_KEYS_BUDDYCOM` / `ENC_KEYS_FILES` / `ENC_KEYS_SENSITIVE`（招待コードの控え） | 用途ごとの主鍵（`kid:base64` をカンマ区切り。先頭が現役の鍵。32バイト）                                                                                                                                        |
| `BUDDYCOM_ENC_KEY`                                                                | Buddycom の初期パスワードの暗号鍵（32バイトの base64）。`ENC_KEYS_BUDDYCOM` がなければ、書くときもこの鍵を使う。両方とも未設定だと配布機能は無効。**失うと保存したパスワードは読めない**（CSV の取り込み直し） |

2段階認証・SAML・OIDC の鍵は Kosensai ID だけが持ちます（KOS には置きません）。

鍵は本番とローカルで別の値にし、Secret に置きます。リポジトリには入れません。

## 来場者アプリの取り込み（得票数・カタログ）

`VOTES_API_URL`・`VOTES_API_TOKEN`・`VOTES_CANDIDATES_URL`、任意で `VOTES_CATALOG_URL`。未設定ならその機能は無効です。

## 本番で起動を止める条件（KOS）

`APP_ENV=production` のとき、次のどれかに当てはまると KOS は起動しません。

- `AUTH_URL` が `https://` で始まらない
- `AUTH_DEV_LOGIN` が設定されている

## データベースに置く設定（`settings`）

| キー                        | 説明                                                                                   |
| --------------------------- | -------------------------------------------------------------------------------------- |
| `migration.route_overrides` | 経路の上書き（JSON。10秒ごとに反映。再起動不要）。[移行の切り替え](migration.md)を参照 |

## accounts（Kosensai ID）の設定

`services/accounts` の `cmd/accounts`（`serve`・`migrate`・`admin grant`・`oidc client add`）が読みます。KOS と同じ環境変数の名前は、KOS と同じ意味で使います（`APP_ENV`・`ADDR`・`SHUTDOWN_TIMEOUT` など）。

| 変数                                                                 | 既定                                                | 説明                                                                                                                                                                                                                                 |
| -------------------------------------------------------------------- | --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ACCOUNTS_DATABASE_URL`                                              | （必須）                                            | Kosensai ID の PostgreSQL（KOS の `DATABASE_URL` とは別の DB）                                                                                                                                                                       |
| `APP_ENV` / `NODE_ENV`                                               | `development`                                       | `production` のとき、下の本番の検査が働く                                                                                                                                                                                            |
| `ADDR` / `PORT`                                                      | `:3002`                                             | 待ち受けるアドレス                                                                                                                                                                                                                   |
| `ID_PUBLIC_ORIGIN`                                                   | —                                                   | Kosensai ID の公開の origin（`https://accounts.nara-kosensai.com`）。OIDC の発行者（`iss`）・SAML の entityID・パスキーの origin・Cookie の Secure の元。**一度登録したあとで変えると、RP と SAML の SP の登録をやり直すことになる** |
| `AUTH_SECRET`                                                        | —                                                   | OTP などの鍵の元。本番は32文字以上のランダム値                                                                                                                                                                                       |
| `WEBAUTHN_RP_ID` / `WEBAUTHN_ORIGINS`                                | RP ID は未設定（パスキー無効） / `ID_PUBLIC_ORIGIN` | パスキーの RP ID。本番は登録可能ドメインの `nara-kosensai.com`（ホストを分けても変えないため）。`WEBAUTHN_ORIGINS` は許すオリジン                                                                                                    |
| `ENC_KEYS_OIDC`                                                      | —                                                   | OIDC の署名鍵を封じる鍵（`kid:base64`、32バイト）。なければ OIDC の入口は 503                                                                                                                                                        |
| `ENC_KEYS_SAML`                                                      | —                                                   | SAML の署名鍵を封じる鍵。なければ SAML の入口は 503                                                                                                                                                                                  |
| `ENC_KEYS_TOTP`                                                      | —                                                   | 2段階認証のシークレットを封じる鍵                                                                                                                                                                                                    |
| `ACCOUNTS_DEV_LOGIN`                                                 | —                                                   | 開発用ログイン（`true` のとき。`development` かつループバックの origin のときだけ有効）。本番では設定しない                                                                                                                          |
| `SYSTEM_OIDC_CLIENT_ID`                                              | —                                                   | KOS の RP のクライアント ID。KOS へ送るアカウントのイベントの `aud` になる                                                                                                                                                           |
| `SYSTEM_EVENTS_URL`                                                  | —                                                   | KOS へアカウントのイベントを送る URL（KOS の `/internal/account-events`。例 `https://system.nara-kosensai.com/internal/account-events`）。空なら送らない                                                                             |
| `ACCOUNTS_RETURN_ORIGINS`                                            | —                                                   | 登録のあとに戻ってよい KOS の origin（カンマ区切り。例 `https://system.nara-kosensai.com`）                                                                                                                                          |
| `SMTP_URL` / `MAIL_FROM`                                             | 空 / `no-reply@nara-kosensai.com`                   | 通知メールの送信先と差出人（ログインには使いません）。`SMTP_URL` 未設定ならメールは送らない                                                                                                                                          |
| `AUTH_MICROSOFT_ENTRA_ID_ID` / `_SECRET`                             | —                                                   | Microsoft Entra ID のログイン（Kosensai ID の側）                                                                                                                                                                                    |
| `AUTH_MICROSOFT_ENTRA_ID_AUTHORITY`                                  | `https://login.microsoftonline.com`                 | 認可サーバー。試験用に変えられる。`https://` 必須                                                                                                                                                                                    |
| `ALLOWED_TENANT_IDS` / `ALLOWED_EMAIL_DOMAINS`                       | —                                                   | Microsoft のログインを許すテナント ID・メールのドメイン（カンマ区切り）。`AUTH_MICROSOFT_ENTRA_ID_ID` と `_SECRET` を設定したら必須（空だと起動しない）                                                                              |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET`                          | —                                                   | Google でのログインと連携（両方あるときだけ有効。[外部アカウントの設定](auth.md#外部アカウントの設定)）                                                                                                                              |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET`                          | —                                                   | GitHub でのログインと連携（両方あるときだけ有効。[外部アカウントの設定](auth.md#外部アカウントの設定)）                                                                                                                              |
| `SHUTDOWN_TIMEOUT` / `BODY_LIMIT_BYTES` / `TRUST_PROXY` / `COMPRESS` | `30s` / `1048576` / `0` / 有効                      | KOS と同じ意味（[基本](#基本-hr)を参照）                                                                                                                                                                                             |

本番（`APP_ENV=production`）で起動を止める条件は、次のとおりです。

- `ACCOUNTS_DATABASE_URL` がない
- `ID_PUBLIC_ORIGIN` が `https://` の origin でない
- `WEBAUTHN_RP_ID` がない（登録可能ドメインを入れる）
- `AUTH_SECRET` が32文字未満か、既定の値
- `ACCOUNTS_DEV_LOGIN` が設定されている

鍵（`ENC_KEYS_*`・`AUTH_SECRET`・RP と service の秘密鍵）は、KOS と Kosensai ID の間で共有しません。
