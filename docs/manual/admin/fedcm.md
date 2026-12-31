# FedCM（Kosensai ID を IdP として使う）

実行委員会の他のアプリ（RP）が、ブラウザの標準の画面（FedCM）で、Kosensai ID のアカウントを使ってログインできるようにします。画面の遷移やポップアップは要りません。FedCM に対応しないブラウザでは、OIDC のリダイレクト（[認証とアカウント](auth.md)）に自動で切り替わります。仕様は `docs/specs/07-fedcm.md` です。

## 構成

| 場所                                                   | 役割                                                                                                    |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| `https://accounts.nara-kosensai.com/fedcm/config.json` | IdP の設定（accounts・assertion・disconnect の各エンドポイント、ログインの画面、見た目）                |
| `https://accounts.nara-kosensai.com/fedcm/accounts`    | ログイン中の人のアカウントと、その人が同意した RP（`approved_clients`）                                 |
| `https://accounts.nara-kosensai.com/fedcm/assertion`   | RP の要求に、認可コードを返す（RP はこれを自分のサーバーで PKCE 付きのトークンに交換する）              |
| `https://accounts.nara-kosensai.com/fedcm/disconnect`  | 人が RP との連携を解いたとき、同意を取り消す（[認証とアカウント](auth.md)の同意と同じ処理）             |
| `https://nara-kosensai.com/.well-known/web-identity`   | ブラウザが IdP の設定を見つけるための印。**登録可能ドメインの直下に置く必要があります**（下の「準備」） |

RP 用の JavaScript は `@kosensai/sso`（`packages/sso`）です。`signIn({ configURL, clientId, redirectUri, scope, onCode })` を呼ぶと、FedCM が使えれば FedCM で、使えなければリダイレクトで認可コードを得て、`onCode` に `code`・`codeVerifier`・`redirectUri` などを渡します。RP のサーバーは、その値を `https://accounts.nara-kosensai.com/oauth2/token` に送って交換します。

## RP を有効にする

RP（OIDC のクライアント）ごとに、FedCM で使う **許可オリジン**（`fedcmOrigins`）を登録します。

- 形式: `scheme://host[:port]` だけ。パス・末尾の `/`・クエリは付けません（例: `https://rp.nara-kosensai.com`）。
- `http` は `localhost` だけ（開発用）。
- 大文字の host は使えません（ブラウザの Origin は小文字で送られるため）。
- 登録と変更は二者承認です（クライアントの作成・変更と同じ手続き）。
- RP のクライアントは、リダイレクトの戻り先（`redirectUris`）に、RP のページを必ず登録します。FedCM の要求では、その戻り先のうち一つを `params.redirect_uri` で指定し、認可コードはその戻り先に結び付けられます。

### 本番の登録（hr-system と pos）の許可オリジン

KOS（`hr-system`）の許可オリジンは `https://system.nara-kosensai.com`、POS（`pos`）は `https://pos.nara-kosensai.com` です。登録の一覧は、次のコマンドで置き換えます（`--fedcm-origin` を繰り返すと、指定した一覧が全部になります。足すのではありません）。本番の環境変数（`ACCOUNTS_DATABASE_URL` など）を設定した、Kosensai ID（`services/accounts`）の場所で実行してください。

```sh
go run ./cmd/accounts oidc client update --id hr-system --fedcm-origin https://system.nara-kosensai.com
go run ./cmd/accounts oidc client update --id pos --fedcm-origin https://pos.nara-kosensai.com
```

- このコマンドは二者承認を通しません（`oidc client add` と同じく、運用の作業に使う CLI です）。変更は、サーバーのログ（`oidc client fedcm origins set`）に残ります。
- 開発（`scripts/dev-setup.sh`）では、KOS は `http://localhost:3000`、POS は `http://localhost:3010` を登録します。
- POS の画面（店舗側のログインの画面 `/login`）も FedCM を使います。

RP の側の条件:

- 公開のクライアント（PKCE）も、機密のクライアント（PAR）も使えます。機密のクライアント（PAR を必須にしているもの）は、**PAR で送った要求**（`request_uri`）だけを FedCM の `params` に入れます。KOS は `POST /api/v1/auth/fedcm/start` で、自分の鍵で PAR に送ります（PAR の規則は変えていません）。
- 公開のクライアントのトークン交換には DPoP の証明が要ります（`@kosensai/sso` の `onCode` を受けるサーバー側で付けてください）。
- KOS のログイン（`/login`）と POS の店舗側のログイン（`/login`）は、`@kosensai/sso` の `requestFedCMCode` で FedCM を呼び、認可コードを `POST /api/v1/auth/fedcm/complete` に送ります。PKCE の verifier は各サーバー（KOS・POS）に置きます。

### 利用者の条件（ブラウザ）

- **Kosensai ID にログインしていること**（FedCM は、ログイン中の人のアカウントを使います。ログインしていなければ、ブラウザは Kosensai ID のログインの画面を開きます）。
- **Chrome・Edge（Chromium）**で動きます。Firefox と Safari は FedCM に対応していないので、自動的に OIDC のリダイレクトになります。
- ブラウザがサードパーティの Cookie を止めていると、FedCM が使えないことがあります。その場合も、リダイレクトに切り替わります（ログインは続けられます）。
- ログインのボタンは1つ（「ログイン」）です。FedCM が閉じられた・使えなかったとき、またはFedCM の開始に失敗したときは、画面に何も出さず、従来のリダイレクトのログインへ自動で移ります。

## 準備: nara-kosensai.com の well-known

ブラウザは、IdP の設定を `https://nara-kosensai.com/.well-known/web-identity`（登録可能ドメインの直下）で探します。`accounts.nara-kosensai.com` の下だけでは足りません。`nara-kosensai.com` のサーバーを管理している人に、次の内容を **転送ではなく直接**（`Content-Type: application/json`）配信してもらってください。

```json
{ "provider_urls": ["https://accounts.nara-kosensai.com/fedcm/config.json"] }
```

この内容は固定です。`accounts.nara-kosensai.com` も、開発などのために同じ経路（`/.well-known/web-identity`）を配ります。nara-kosensai.com の直下に置けない場合は、FedCM を提供せず、OIDC のリダイレクトだけにします（その場合、RP は `signIn` が自動でリダイレクトに切り替わるので、コードの変更は要りません）。

## 動作の確認

次の二つは、ブラウザの外からでも取得できます。

```sh
curl -s https://accounts.nara-kosensai.com/fedcm/config.json
curl -s https://nara-kosensai.com/.well-known/web-identity
```

`accounts`・`assertion`・`disconnect` は、ブラウザ（`Sec-Fetch-Dest: webidentity`）からの要求だけを受けます。`curl` で叩いても 403 になるのが正しい動きです。

## 同意と連携の解除

- RP が初めて `disclosure_text_shown` 付きで要求すると、同意を記録します（既定のスコープは `openid profile email`）。それより広いスコープ（例: `offline_access`）は、Kosensai ID の同意の画面に送られます。
- 公式アプリ（first-party）の初回は、開示の有無にかかわらず Kosensai ID の同意の画面に送ります（公式の印を見せるため）。
- 人が連携を解くと（`disconnect`）、その RP への同意とトークンを取り消します。次回は同意が求められます。

## ログインの状態（Login Status API）

Kosensai ID は、ログインの応答に `Set-Login: logged-in`、ログアウトや失効の応答に `Set-Login: logged-out` を付けます。ログアウトの後は、ブラウザが FedCM の UI を出さなくなります。

## 監査と制限

- 監査の記録: `fedcm.assertion`（成功・保留・拒否）と `fedcm.disconnect`。個人の情報は含みません。
- `assertion` は IP ごとに 1 時間 300 回まで（超えると 429）。
- PAR で送った要求（`request_uri`）は 60 秒・1回限りです。ログインの画面を開いてから 60 秒以内に、FedCM の画面で続けてください（過ぎたら、ログインの画面をもう一度開きます）。
- ブラウザの対応は変わりやすいので、新しいブラウザの対応は、リリースの前に確認してください。
- FedCM に対応しないブラウザでは、OIDC のリダイレクトで同じようにログインできます。
- Cookie は `SameSite=None; Secure` で送ります（https のとき）。http（開発）では FedCM のログインは動きません。
