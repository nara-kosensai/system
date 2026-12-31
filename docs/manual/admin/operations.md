# 運用と障害対応

Kosensai ID（accounts）と KOS（system）は、別のプロセス・別のデータベースで動きます。それぞれの死活・マイグレーション・障害の見方を分けて書いています。

## 死活監視

| サービス                              | URL        | 内容                                                                   |
| ------------------------------------- | ---------- | ---------------------------------------------------------------------- |
| KOS（system、既定 `:3001`）           | `/healthz` | プロセスが生きているか                                                 |
| KOS（system、既定 `:3001`）           | `/readyz`  | DB に繋がり、マイグレーションが済んでいるか                            |
| Kosensai ID（accounts、既定 `:3002`） | `/healthz` | プロセスが生きているか                                                 |
| Kosensai ID（accounts、既定 `:3002`） | `/readyz`  | `ACCOUNTS_DATABASE_URL` の DB に繋がり、マイグレーションが済んでいるか |

## マイグレーション

DB は2つあります。**KOS の DB**（`DATABASE_URL`）と **Kosensai ID の DB**（`ACCOUNTS_DATABASE_URL`）です。どちらも goose で、マイグレーションは実行ファイルに埋め込まれています。

```sh
# KOS の DB
cd services/system
go run ./cmd/hr migrate up
go run ./cmd/hr migrate status   # 適用状況を表示

# Kosensai ID の DB（KOS の DB とは別。Kosensai ID を立てるときに最初に行う）
cd services/accounts
go run ./cmd/accounts migrate up
go run ./cmd/accounts migrate status
```

新しい DB は `up` だけです。本番では、デプロイのときに Pod の起動の前に自動で流れるので、手で流す必要はありません。

## バックアップ

定期的な自動のバックアップは、**まだありません**。デプロイの前と、データを大きく変える前に、手で取ります。KOS と Kosensai ID の両方の DB を取ってください。

```sh
pg_dump -Fc "$DATABASE_URL" > hr-$(date +%Y%m%d-%H%M%S).dump
pg_dump -Fc "$ACCOUNTS_DATABASE_URL" > accounts-$(date +%Y%m%d-%H%M%S).dump
pg_restore -f /dev/null hr-….dump    # 最後まで読めるかを確かめる
```

ファイルには個人情報が入っています。共有の場所やリポジトリに置かないでください。

## Kosensai ID の定期作業

- **SAML の証明書の期限**: SAML の署名鍵（Kosensai ID の IdP の機能）の期限は、Kosensai ID が通知します。通知を受けたら、鍵を更新して二者承認で有効にします。Buddycom は SAML を使わないので、この鍵は Buddycom には関係しません。
- **休眠**: 長く使っていないアカウントは、休眠になります（状態は [認証とアカウント](auth.md) を見てください）。KOS は毎朝5時に「次の年度もまだ使う人」の一覧を Kosensai ID へ送ります（`cd services/system && go run ./cmd/hr accounts send-retained` で手動でも送れます）。Kosensai ID は、48 時間より古い一覧では休眠にしません（何も変えず警告を残します）。

## 停止・再起動

どちらのサービスも、停止の合図を受けると、処理中の要求を `SHUTDOWN_TIMEOUT`（既定30秒）まで待ってから終わります。

## 障害のとき

| 症状                                                           | 確認と対処                                                                                                                                                                        |
| -------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 起動しない（どちらも）                                         | エラーに設定の誤りが全部出ます。本番の起動を止める条件を確認（KOS は [config](config.md#本番で起動を止める条件)、Kosensai ID は [config](config.md#accounts-kosensai-id-の設定)） |
| `/readyz` が失敗                                               | その DB への接続と、`migrate status` を確認                                                                                                                                       |
| KOS でログインできない（KOS → Kosensai ID へ送られ、戻らない） | `ACCOUNTS_ISSUER`・`AUTH_URL`・`SYSTEM_OIDC_CLIENT_ID` と、Kosensai ID 側の RP の登録（リダイレクト URI）を確認                                                                   |
| Kosensai ID でログインできない                                 | `ID_PUBLIC_ORIGIN`・`WEBAUTHN_RP_ID`・Microsoft・Google・GitHub の設定（リダイレクト URI）を確認                                                                                  |
| KOS のセッションが閉じない（ログアウトが届かない）             | Kosensai ID 側の Back-Channel Logout の送り先（`--backchannel`）と、KOS の `/backchannel-logout` の到達性を確認                                                                   |
| KOS の人の情報が古い（停止・名前の変更が反映されない）         | Kosensai ID から KOS へのイベント（`SYSTEM_EVENTS_URL`）は、送れなかったものを再送します（アウトボックス）。`SYSTEM_EVENTS_URL` の設定と KOS の受け口を確認                       |
| 本人の画面に Buddycom のログイン情報が出ない                   | 配布期間中か、「Buddycom > ログイン情報」に登録があるかを確認（[配布の手順](licenses.md)）                                                                                        |
| 「PDF出力が未設定です」と出る                                  | `GOTENBERG_URL` が空です。設定と、Gotenberg が動いているかを確認（[PDF の変換](files.md#pdf-の変換gotenberg)）                                                                    |
| 自動割り当てが失敗する                                         | `HIGHS_PATH` と、`/tmp` に書けるかを確認                                                                                                                                          |
| 圧縮まわりの不具合                                             | `COMPRESS=off`                                                                                                                                                                    |

## CSP の違反報告

すべての応答に CSP（強制版と、目標の Report-Only 版）が付き、違反は `POST /api/v1/reports` に届いて表 `csp_reports` に集計されます。

- 同じ違反は件数だけ増える。URL のクエリ・フラグメントは除き、`sample` は保存しない
- ブラウザ拡張が起こした違反や、ほかのサイトの画面の報告は捨てる
- 本文は 64KB、IP ごとに 60件/分まで。最後の報告から90日で消える
- Report-Only の違反が0になるまで、目標の CSP は強制しない（SPEC-19）

## 秘密と鍵

- **KOS**: `ENC_KEYS_*`・RP と service の秘密鍵（`SYSTEM_OIDC_KEY`・`SYSTEM_SERVICE_KEY`）は Secret に置き、本番とローカルで別の値にします
- **Kosensai ID**: `AUTH_SECRET`・`ENC_KEYS_OIDC`・`ENC_KEYS_SAML`・`ENC_KEYS_TOTP` は、KOS と共有しません。2段階認証と SAML・OIDC の鍵は Kosensai ID だけが持ちます
- 鍵の入れ替え: `ENC_KEYS_*` は `kid:base64` のカンマ区切りで、**先頭が現役**。古い鍵は残して先頭に新しい鍵を足します
- Buddycom の鍵 `BUDDYCOM_ENC_KEY` を失うと、保存したパスワードは読めません。CSV を取り込み直します
- Buddycom の CSV（`buddycom*.csv`）はリポジトリに置かない（`.gitignore` 済み）

## Buddycom の配布を始める前に

別のユーザーのアカウントでログインして、他人のログイン情報が表示されないことを確認してください。
