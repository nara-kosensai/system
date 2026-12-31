# SPEC-07 FedCM（IdP として）

- 計画書: §4-9 / フェーズ: P5 / 依存: SPEC-06
- 共通の約束: [README](README.md) §2

## 1. 目的

実行委員会の他のアプリ（RP）が、ブラウザの標準 UI（FedCM）で、画面遷移やポップアップなしにこのアプリのアカウントでログインできるようにする。非対応のブラウザでは SPEC-06 の OIDC リダイレクトに自動で戻る。

## 2. 範囲

**含む**: well-known ファイル、IdP 設定ファイル、accounts・id_assertion・disconnect の各エンドポイント、Login Status API、RP 用の JS ライブラリ `@kosensai/sso`。

**含まない**: Google への RP としての FedCM（SPEC-04）。

## 3. 前提

- IdP の設定ファイルの URL（`configURL`）: `https://accounts.nara-kosensai.com/fedcm/config.json`（IdP は Kosensai ID の accounts。`ID_PUBLIC_ORIGIN`）
- **`https://nara-kosensai.com/.well-known/web-identity` は登録可能ドメインの直下に置く必要がある。** IdP は `accounts.nara-kosensai.com`（Kosensai ID）なので、`nara-kosensai.com` のサーバー（別の管理）に、このファイルを直接配信してもらう（転送ではなく）。中身は固定なので、静的ファイルとして置ければよい。accounts も開発用に同じ経路を配る。
- ブラウザの対応状況は変わりやすいので、P5 の開始時に再確認し、ADR に残す。

## 4. 機能要件

| ID       | 要件                                                                                                                                                                                                                                                                                                                         | 強さ |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 07-FR-01 | `/.well-known/web-identity`（`nara-kosensai.com`）は `{"provider_urls":["https://accounts.nara-kosensai.com/fedcm/config.json"]}`。`accounts_endpoint`・`login_url` も well-known に書く形式があれば、それに合わせる                                                                                                         | 必須 |
| 07-FR-02 | `config.json`: `accounts_endpoint`、`id_assertion_endpoint`、`login_url`（`/login?fedcm=1`）、`disconnect_endpoint`、`branding`（背景色・文字色・アイコン。SPEC-18 のトークンから生成）                                                                                                                                      | 必須 |
| 07-FR-03 | accounts エンドポイント: `Sec-Fetch-Dest: webidentity` を必須にし、セッションの Cookie で本人を特定して、`accounts: [{ id, name, email, picture?, approved_clients }]` を返す。未ログインなら 401                                                                                                                            | 必須 |
| 07-FR-04 | `approved_clients` には、本人が同意済みのクライアント ID を入れる（SPEC-06 の同意）                                                                                                                                                                                                                                          | 必須 |
| 07-FR-05 | id_assertion エンドポイント: `Sec-Fetch-Dest: webidentity` を必須にし、`Origin` が `client_id` の `fedcm_origins` と一致することを検査する。CORS は `Access-Control-Allow-Origin: <Origin>`・`Access-Control-Allow-Credentials: true`。本文の `account_id`・`client_id`・`nonce`・`disclosure_text_shown`・`params` を受ける | 必須 |
| 07-FR-06 | id_assertion の応答の `token` は、既定で **認可コード**（RP がサーバーで SPEC-06 のトークンエンドポイントに PKCE 付きで交換する）。`params` は、PAR で送った要求の `request_uri`（PAR を要るクライアント。PKCE・戻り先・nonce は PAR の中身）か、`code_challenge`（S256）と `redirect_uri` のどちらかがない要求は拒否する    | 必須 |
| 07-FR-07 | 同意がまだなら、`disclosure_text_shown=true` のときに同意を保存する。必要な同意画面を出すべき場合（スコープの追加など）は、`continue_on`（IdP の画面を開かせる）で同意画面を出す。`first_party` は初回に必ず同意画面を出す                                                                                                   | 推奨 |
| 07-FR-08 | disconnect エンドポイント: 指定のクライアントへの同意を取り消し、`account_id` を返す（SPEC-06 の 06-FR-31 と同じ処理）                                                                                                                                                                                                       | 必須 |
| 07-FR-09 | Login Status API: ログインの応答に `Set-Login: logged-in`、ログアウト・失効の応答に `Set-Login: logged-out` を付ける。JS からは `navigator.login.setStatus()` も呼ぶ                                                                                                                                                         | 必須 |
| 07-FR-10 | `@kosensai/sso`（RP 用ライブラリ）: `IdentityCredential` があれば FedCM（`mode` は可能なら Button モード）、なければ OIDC のリダイレクト（PKCE 付き）。どちらでも RP のサーバーに認可コードを渡す同じ形のコールバックを呼ぶ                                                                                                  | 必須 |
| 07-FR-11 | FedCM のエンドポイントは、Cookie を受け取るが CSRF の検査（SPEC-19 の `Sec-Fetch-Site`）の対象から外す。代わりに `Sec-Fetch-Dest: webidentity` と `Origin` の照合で守る                                                                                                                                                      | 必須 |

## 5. 受け入れ基準

- Chromium の E2E で、テスト用の RP から FedCM でログインし、RP のサーバーが認可コードをトークンに交換できる。
- 登録されていない `Origin` からの id_assertion 要求が拒否される。`Sec-Fetch-Dest` がない要求も拒否される。
- WebKit・Firefox の E2E で、`@kosensai/sso` がリダイレクトに切り替わってログインできる。
- このアプリでログアウトすると、ブラウザのログイン状態が `logged-out` になり、FedCM の UI が出なくなる。
- disconnect で同意が取り消され、次回は同意が求められる。

## 6. 未決事項

- `nara-kosensai.com` の直下に well-known を置けるか（サーバーの管理者に確認）。置けない場合、FedCM は提供せず OIDC リダイレクトだけにする。
