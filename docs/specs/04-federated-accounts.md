# SPEC-04 外部アカウントの連携（Google・GitHub）

- 関連: SPEC-03（ID 基盤。ログインの方針）、SPEC-07（FedCM）、[セットアップ（管理者）](../manual/admin/auth.md)
- 決定（2026-12-20）: 外部のアカウントは Google と GitHub。Hatena は使わない。最初のログインは Microsoft。

## 1. 目的

Google・GitHub のアカウントを、本人が明示的に連携したときに限り、ログインの手段として使えるようにする。Microsoft（学校のアカウント）の連携がある人だけが使える。

## 2. 範囲

**含む**: Google（OIDC）と GitHub（OAuth）の連携・ログイン・解除、有効な設定があるものだけ画面に出すこと、設定（ID と秘密）の読み込み。

**含まない**: Hatena（使わない）、Google の RISC（Cross-Account Protection）（任意。今は実装しない）、FedCM での Google ログイン（SPEC-07 の RP 側の話。今は実装しない）、Microsoft（SPEC-03）。

## 3. 機能要件

### 3-1. 原則

| ID       | 要件                                                                                                                                                                     | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 04-FR-01 | 連携は、ログイン済みの本人が設定画面から行うか、最初のログインで自動に結び付く（検証済みのメールが一致するとき）場合だけ。それ以外で連携を作らない                       | 必須 |
| 04-FR-02 | Google・GitHub のログインは、その人に Microsoft の連携があるときだけ。ないときは `microsoft_first` で拒否する                                                            | 必須 |
| 04-FR-03 | 結び付けのキーは `(provider, subject)`。subject は Google は `sub`、GitHub は数値の `id`。表示名・メール・`login` はキーにしない                                         | 必須 |
| 04-FR-04 | 外部のアクセストークン・リフレッシュトークンを保存しない。識別子と検証済みのメールを得たら破棄する                                                                       | 必須 |
| 04-FR-05 | 連携の一覧・結び付け・解除は、操作履歴に残す（`identity.federated.*`）                                                                                                   | 必須 |
| 04-FR-06 | 外部のアカウントだけでログインした人の `amr` は `["google"]`・`["github"]` とし、`aal1`。2つ目の確認（認証アプリ）は任意で、登録した人だけ求める（SPEC-03 03-FR-62・63） | 必須 |

### 3-2. 自動の結び付けと連携

| ID       | 要件                                                                                                                                           | 強さ |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 04-FR-10 | 初回のログイン（連携がない）で、**検証済み**のメールがアカウントのメールと一致し、その人に Microsoft の連携があれば、自動で連携する            | 必須 |
| 04-FR-11 | 未検証のメールでは連携しない（`email_unverified`）。一致する人が二人以上なら拒否（`ambiguous_email`）                                          | 必須 |
| 04-FR-12 | 提供元の ID が別の人に結び付いている、またはその人に同じ提供元の別の ID が結び付いているときは拒否（`conflict`）                               | 必須 |
| 04-FR-13 | 設定画面の「結び付ける」は、ログイン済みの人だけ。`purpose=link` で始め、戻りは設定の画面（成功は `linked=<provider>`、失敗は `error=<理由>`） | 必須 |
| 04-FR-14 | 解除は設定画面の「外す」。Google・GitHub のみ。Microsoft の連携は外せない（`ErrLastMicrosoft`、409）                                           | 必須 |

### 3-3. プロバイダごと

**Google（OpenID Connect）**

| ID       | 要件                                                                                                                                                                                                                    | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 04-FR-20 | 認可コード + PKCE（S256）、`state`、`nonce`。スコープは `openid email profile`                                                                                                                                          | 必須 |
| 04-FR-21 | ID トークンは Google の JWKS（`https://www.googleapis.com/oauth2/v3/certs`）で署名を検査する。`iss` は `https://accounts.google.com` か `accounts.google.com`、`aud` は自分のクライアント ID、`exp`・`nonce` を検査する | 必須 |
| 04-FR-22 | `email_verified` が真のときだけ、メールを使う                                                                                                                                                                           | 必須 |

**GitHub（OAuth 2.0）**

| ID       | 要件                                                                                                                         | 強さ |
| -------- | ---------------------------------------------------------------------------------------------------------------------------- | ---- |
| 04-FR-30 | 認可コード + `state`（PKCE は送るが、GitHub が無視しても動くこと）。スコープは `read:user user:email`                        | 必須 |
| 04-FR-31 | トークン交換の後、`GET /user`（`id`・`login`・`name`）と `GET /user/emails` を呼ぶ。メールは `verified: true` のものだけ使う | 必須 |
| 04-FR-32 | 外部への通信はタイムアウトのある HTTP クライアントで行う（既定 10 秒）                                                       | 必須 |

## 4. 設定

| 環境変数                                   | 内容                                               |
| ------------------------------------------ | -------------------------------------------------- |
| `GOOGLE_CLIENT_ID`・`GOOGLE_CLIENT_SECRET` | Google の OAuth クライアント。両方あるときだけ有効 |
| `GITHUB_CLIENT_ID`・`GITHUB_CLIENT_SECRET` | GitHub の OAuth アプリ。両方あるときだけ有効       |

リダイレクト URI は `{ID_PUBLIC_ORIGIN}/api/v1/auth/google/callback` と `{ID_PUBLIC_ORIGIN}/api/v1/auth/github/callback`。登録の手順は[管理者のマニュアル](../manual/admin/auth.md#外部アカウントの設定)。

## 5. データモデル

`federated_identity`（SPEC-03 §5）。`provider` は `microsoft`・`google`・`github`。Google・GitHub は人ごとに1つまで（部分一意インデックス）。

## 6. API

| エンドポイント                               | 用途                                             |
| -------------------------------------------- | ------------------------------------------------ |
| `GET /api/v1/auth/google/start`・`/callback` | Google の開始・戻り（`purpose`・`return_to`）    |
| `GET /api/v1/auth/github/start`・`/callback` | GitHub の開始・戻り（同じ）                      |
| `GET /api/v1/me/federations`                 | 自分の連携の一覧                                 |
| `DELETE /api/v1/me/federations/{provider}`   | 連携を外す（Microsoft は 409）                   |
| `GET /api/v1/meta`                           | 有効な提供元（`features` に `google`・`github`） |

## 7. 画面

- ログイン画面: 「Microsoft（学校のアカウント）でログイン」の下に、有効な「Google でログイン」「GitHub でログイン」。注記: Google・GitHub は、先に Microsoft の連携が要る。
- 設定画面「連携するアカウント」: Microsoft・Google・GitHub の状態。未連携は「結び付ける」、連携済みは「外す」（Microsoft は「外せません」）。

## 8. セキュリティ

- `state` と `nonce`、PKCE は事前セッションに持ち、1回限りで照合する。ほかの提供元の `state` は通らない。
- 提供元の秘密は Secret で管理し、ログに出さない。
- 戻りの理由（`microsoft_first`・`conflict`・`email_unverified`）は、画面の文として出すだけで、提供元の情報は出さない。

## 9. 監査

`identity.login`（提供元・拒否の理由）、`identity.federated.auto_link`・`identity.federated.link`・`identity.federated.unlink`。

## 10. 受け入れ基準

- Microsoft の連携がない人は、Google・GitHub で入れない（`microsoft_first`）。
- 検証済みのメールが一致し、Microsoft の連携がある人は、自動で連携され、以後は連携の人として入れる。
- 未検証のメールでは連携されない（`email_unverified`）。提供元の ID が別の人にあれば拒否（`conflict`）。
- 有効な設定がないプロバイダは、ログインの画面にも、API の入口にも出ない（404）。
- Microsoft の連携は外せない（409）。

## 11. 未決事項

- Google の RISC（Cross-Account Protection）を入れるか（任意。提供元のアカウントが停止されたときの追い出し）。
- GitHub のトークンの失効（今はトークンを保存しないので、呼ばない）。
