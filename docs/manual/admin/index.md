# システム管理者向けマニュアル

このセクションは、システムを動かす・設定する人（デプロイ、環境変数、認証、運用）向けです。シフト調整など管理画面の業務は[シフト調整の流れ](shift-operations.md)にあります。

::: info このマニュアルの範囲
内容は現在のコード（`services/accounts/`・`services/system/`・`web/`）と `docs/specs/` に基づきます。まだ作っていない機能は「まだありません」と明記し、手順は書きません。コードと食い違ったら、コードが正です（直してください）。
:::

## 構成

ログインを担う **Kosensai ID** と、業務の **KOS** を、別のサービスとして動かします。KOS は Kosensai ID を使う側（RP）です。

```
ブラウザ ─┬─ accounts.nara-kosensai.com（Kosensai ID・Go・DB は accounts）
          │     ログイン・パスキー・認証アプリ・Microsoft・セッション・同意・ID の管理
          │       ▲ OpenID Connect（認可コード + PKCE、PAR）／ Back-Channel Logout
          │       │ 人のイベント（作成・停止など）
          └─ system.nara-kosensai.com（KOS・Go・DB は system）
                業務（部門・参加・シフト・書類・Buddycom の配布など）
```

| 部品                                | 役割                                                                                                                            |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Kosensai ID（`services/accounts/`） | ID の基盤。人・ログイン・セッション・OIDC Provider・SAML IdP（SP の登録。Buddycom では使わない）。DB は `ACCOUNTS_DATABASE_URL` |
| KOS（`services/system/`）           | 業務と、Kosensai ID の RP。画面・API・マニュアルを1つの Go のプロセスで配る。DB は `DATABASE_URL`                               |
| POS（`services/pos/`）              | 模擬店のレジ・モバイルオーダー。KOS とは別のプロセス・イメージ（`hr-pos`）。DB は KOS と共用                                    |
| SPA（`web/`）                       | KOS の画面。Kosensai ID の画面は `packages/accounts-ui`、POS の画面は `packages/pos-ui`                                         |
| Gotenberg                           | 提出の PDF などを作る変換のサービス（[PDF の変換](files.md#pdf-の変換gotenberg)）                                               |
| このマニュアル                      | `docs/manual/`。ビルドすると `web/dist/manual/` に入り、KOS の `/manual/` で配られる                                            |

Kosensai ID と KOS は、同じリポジトリ（モノレポ）にありますが、DB は別々です。ID の鍵（`ENC_KEYS_*`・`AUTH_SECRET`）と KOS の鍵は共有しません。

## どの段階か

| 項目                                                                 | 状態                                                                                                           |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Kosensai ID（ログイン・パスキー・認証アプリ・Microsoft・セッション） | 本番で稼働中                                                                                                   |
| KOS のログインを Kosensai ID へ（OIDC の RP）                        | 本番で稼働中                                                                                                   |
| 二者承認・OIDC Provider・SAML IdP（SP の登録）。招待は KOS が持つ    | Kosensai ID に実装済み（[認証とアカウント](auth.md)）                                                          |
| 人のイベント（KOS へ）                                               | 実装済み（`SYSTEM_EVENTS_URL`）。Buddycom の許可の同期は廃止（2026-12-26）                                     |
| 旧 KOS の人・ログインの Kosensai ID への移行                         | 済み（[記録](migration.md#kosensai-id-の分離移行の日の手順)）                                                  |
| **本番のデプロイ**                                                   | Go のイメージ（`services/system/Dockerfile`・`services/accounts/Dockerfile`）で稼働中（[デプロイ](deploy.md)） |
| シフト・自動割り当て・Buddycom・マップ・組織図・利用者               | すべて Go（2026-12-24 に切り替え）                                                                             |
| 添付ファイルの R2 への保存・`files.nara-kosensai.com`                | 実装済み。本番は未設定で、添付は DB に置いています（[設定の手順](files.md)）                                   |
| FedCM（Kosensai ID を IdP として。Login Status・`@kosensai/sso`）    | 実装済み（[FedCM](fedcm.md)。`nara-kosensai.com` の well-known は別途配信が要る）                              |
| 外部アカウント（Google・GitHub）                                     | 設定すると使えます（[外部アカウントの設定](auth.md#外部アカウントの設定)）。Hatena は使いません                |

次に読むページ: [デプロイ](deploy.md) → [環境変数・設定](config.md) → [認証とアカウント](auth.md) → [運用と障害対応](operations.md)
