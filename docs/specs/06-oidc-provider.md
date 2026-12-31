# SPEC-06 OIDC Provider

- 計画書: §4-7 / フェーズ: P5 / 依存: SPEC-03, SPEC-05
- 共通の約束: [README](README.md) §2

## 1. 目的

このアプリを OpenID Connect の Provider（OP）にし、実行委員会の他のアプリ（RP）に SSO を提供する。OAuth 2.0 の現行のベストプラクティス（RFC 9700）と OAuth 2.1 の方針に沿い、古い方式は提供しない。

## 2. 範囲

**含む**: Discovery、JWKS、認可エンドポイント（PAR 必須を含む）、トークンエンドポイント、UserInfo、Introspection、Revocation、End Session、Back-Channel Logout、DPoP、クライアントの登録と管理、同意、スコープとクレーム、署名鍵の管理。

**含まない**: FedCM（SPEC-07）、SAML（SPEC-08）、動的クライアント登録（提供しない）。

## 3. エンドポイント

発行者（`iss`）は `https://hr.nara-kosensai.com`。

| エンドポイント | パス                                |
| -------------- | ----------------------------------- |
| Discovery      | `/.well-known/openid-configuration` |
| JWKS           | `/oauth2/jwks`                      |
| 認可           | `/oauth2/authorize`                 |
| PAR            | `/oauth2/par`                       |
| トークン       | `/oauth2/token`                     |
| UserInfo       | `/oauth2/userinfo`                  |
| Introspection  | `/oauth2/introspect`                |
| Revocation     | `/oauth2/revoke`                    |
| End Session    | `/oauth2/logout`                    |

## 4. 機能要件

### 4-1. フローと要求

| ID       | 要件                                                                                                                                                                                                           | 強さ |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 06-FR-01 | `response_type=code` だけを受け付ける。Implicit・ハイブリッド・Resource Owner Password は提供しない                                                                                                            | 必須 |
| 06-FR-02 | PKCE（`S256`）を全クライアントに必須。`plain` は拒否                                                                                                                                                           | 必須 |
| 06-FR-03 | 機密クライアントは PAR を必須（`require_pushed_authorization_requests`）。`request_uri` は1回限り、60秒                                                                                                        | 必須 |
| 06-FR-04 | `redirect_uri` は登録と完全一致（ワイルドカード・部分一致なし）。`http` はローカルホストの開発用クライアントだけ                                                                                               | 必須 |
| 06-FR-05 | 認可応答に `iss` を付ける（RFC 9207）                                                                                                                                                                          | 必須 |
| 06-FR-06 | 認可コード: 32バイト、1回限り、60秒。2回目の使用を検知したら、そのコードから出したトークンをすべて失効させる                                                                                                   | 必須 |
| 06-FR-07 | `prompt`（`none`・`login`・`consent`・`select_account`）、`max_age`、`acr_values`（`aal1`・`aal2`）、`login_hint` に対応する。`acr_values=aal2` を満たさないセッションには、2要素目（パスキーか TOTP）を求める | 必須 |
| 06-FR-08 | クライアント認証: 機密クライアントは `private_key_jwt`（推奨）か `client_secret_basic`。公開クライアントは `none` + DPoP                                                                                       | 必須 |

### 4-2. トークン

| ID       | 要件                                                                                                                                                                                 | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 06-FR-10 | ID トークン: ES256。`iss`・`sub`・`aud`・`exp`（5分）・`iat`・`auth_time`・`nonce`・`amr`・`acr`・`sid`、要求されたクレーム                                                          | 必須 |
| 06-FR-11 | `sub` はクライアントのセクターごとの仮名（pairwise）を既定にする。実行委員会の内部アプリ（`first_party`）は public の `sub`（人の UUID）にできる                                     | 必須 |
| 06-FR-12 | アクセストークン: JWT（RFC 9068、`typ: at+jwt`）、ES256、有効10分。`aud` はリソースごとに指定（`resource` パラメータ、RFC 8707）                                                     | 必須 |
| 06-FR-13 | リフレッシュトークン: 不透明、ローテーション必須。使用済みのものが再び来たら、その系列（family）をすべて失効させる。系列の最長は30日、無操作14日                                     | 必須 |
| 06-FR-14 | DPoP（RFC 9449）: 公開クライアントは必須、機密クライアントは任意。DPoP 証明の `jti` は60秒間の重複を拒否し、`htm`・`htu`・`iat`・`ath` を検査。発行するトークンに `cnf.jkt` を入れる | 必須 |
| 06-FR-15 | 人が停止・休眠したら、その人のリフレッシュトークンをすべて失効させ、Back-Channel Logout を送る                                                                                       | 必須 |

### 4-3. スコープとクレーム

| スコープ            | クレーム                                                                                      |
| ------------------- | --------------------------------------------------------------------------------------------- |
| `openid`            | `sub`                                                                                         |
| `profile`           | `name`（表示名）、`kosensai:affiliation`（`student`・`teacher`・`external`）                  |
| `email`             | `email`、`email_verified`（常に true。登録済みのアドレスのみ）                                |
| `kosensai:roles`    | `kosensai:staff`（当年度の部門・役職の配列）、`kosensai:admin`                                |
| `kosensai:orgs`     | `kosensai:memberships`（当年度の参加ごとの団体名・種類・役割）                                |
| `kosensai:edition`  | `kosensai:edition`（年度の番号と日程）                                                        |
| （ID トークンのみ） | `kosensai_signup`（登録チケットでログインしたときの招待の id。[KOS との契約](#kos-との契約)） |

| ID       | 要件                                                                                     | 強さ |
| -------- | ---------------------------------------------------------------------------------------- | ---- |
| 06-FR-20 | クライアントごとに、要求してよいスコープを登録で制限する。登録外のスコープは黙って落とす | 必須 |
| 06-FR-21 | 学籍番号・電話番号・健康情報はどのスコープでも出さない                                   | 必須 |

### 4-4. 同意

| ID       | 要件                                                                                                                                                                                                        | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 06-FR-30 | すべてのクライアントで、初回と、スコープが増えたときに同意を求める（2026-12-24 決定: `first_party` も省略しない）。`first_party` には、画面の下に公式の印（青いチェックマークと「公式アプリ」の文字）を出す | 必須 |
| 06-FR-31 | 同意は人 × クライアント × スコープで保存し、設定画面の「連携しているアプリ」で一覧・取り消しができる。取り消すとそのクライアントのリフレッシュトークンを失効させる                                          | 必須 |

### 4-5. ログアウト

| ID       | 要件                                                                                                                                                                                                            | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 06-FR-40 | RP 起点のログアウト（`id_token_hint`・`post_logout_redirect_uri`（登録と完全一致）・`state`）                                                                                                                   | 必須 |
| 06-FR-41 | Back-Channel Logout: このアプリでログアウト・セッション失効・停止が起きたら、そのセッション（`sid`）で SSO した RP の `backchannel_logout_uri` にログアウトトークンを POST する。失敗は River で再送（最大5回） | 必須 |

### 4-6. クライアントと鍵の管理

| ID       | 要件                                                                                                                                                                                                                                                                     | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 06-FR-50 | クライアントの登録・変更・削除は管理者が行い、二者承認（SPEC-03）を必須にする                                                                                                                                                                                            | 必須 |
| 06-FR-51 | クライアントの属性: 名前、ロゴ、種類（機密・公開）、`first_party`、`redirect_uris`、`post_logout_redirect_uris`、`backchannel_logout_uri`、許可スコープ、`subject_type`、認証方式、JWKS（`private_key_jwt` の場合）、トークンの有効期間、FedCM の許可オリジン（SPEC-07） | 必須 |
| 06-FR-52 | `client_secret` は作成時に一度だけ表示し、Argon2id で保存する                                                                                                                                                                                                            | 必須 |
| 06-FR-53 | 署名鍵（ES256）は90日ごとに自動で新しい鍵を作り、7日間は JWKS に新旧を並べてから切り替える。旧鍵は切り替えから30日間 JWKS に残す。鍵は `crypto.Envelope` で暗号化して DB に保存                                                                                          | 必須 |
| 06-FR-54 | 鍵の緊急の更新（漏えい時）は二者承認で即時に行う                                                                                                                                                                                                                         | 必須 |

## 5. ライブラリ

`zitadel/oidc`（OP）を使い、ストレージのインターフェース（クライアント、認可要求、トークン、鍵）を自前の PostgreSQL 実装で満たす。PAR・DPoP など、ライブラリで足りない部分は自前で実装し、OpenID の適合性テスト（OIDC Basic OP、FAPI 2.0 の該当部分）を CI の定期ジョブで回す。

## 6. データモデル

```sql
CREATE TABLE oauth_client (
  id text PRIMARY KEY,                       -- client_id
  name text NOT NULL, logo_url text,
  kind text NOT NULL CHECK (kind IN ('confidential','public')),
  first_party boolean NOT NULL DEFAULT false,
  redirect_uris text[] NOT NULL, post_logout_redirect_uris text[] NOT NULL DEFAULT '{}',
  backchannel_logout_uri text,
  allowed_scopes text[] NOT NULL,
  subject_type text NOT NULL DEFAULT 'pairwise',
  sector_id text NOT NULL,
  auth_method text NOT NULL, secret_hash text, jwks jsonb,
  fedcm_origins text[] NOT NULL DEFAULT '{}',
  access_token_ttl interval NOT NULL DEFAULT '10 minutes',
  disabled_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE oauth_auth_request (id uuid PRIMARY KEY, client_id text NOT NULL, params jsonb NOT NULL,
  person_id uuid, session_id uuid, code_hash bytea UNIQUE, code_used_at timestamptz,
  expires_at timestamptz NOT NULL);
CREATE TABLE oauth_refresh_token (id uuid PRIMARY KEY, family_id uuid NOT NULL, token_hash bytea UNIQUE NOT NULL,
  client_id text NOT NULL, person_id uuid NOT NULL, session_id uuid, scopes text[] NOT NULL, dpop_jkt text,
  issued_at timestamptz NOT NULL, used_at timestamptz, revoked_at timestamptz, family_expires_at timestamptz NOT NULL);
CREATE TABLE oauth_consent (person_id uuid, client_id text, scopes text[] NOT NULL, granted_at timestamptz NOT NULL,
  PRIMARY KEY (person_id, client_id));
CREATE TABLE oauth_sso_session (session_id uuid, client_id text, sid text NOT NULL, PRIMARY KEY (session_id, client_id));
CREATE TABLE signing_key (kid text PRIMARY KEY, use text NOT NULL,   -- oidc | saml | internal
  alg text NOT NULL, private_enc bytea NOT NULL, public_jwk jsonb NOT NULL, cert_pem text,
  state text NOT NULL CHECK (state IN ('next','active','retired')), activated_at timestamptz, retired_at timestamptz);
CREATE TABLE dpop_jti (jti text PRIMARY KEY, seen_at timestamptz NOT NULL);   -- 60秒で掃除
```

## 7. 画面

- 同意画面: クライアントのロゴと名前、求められている情報の一覧、「許可する」「キャンセル」。
- 設定 > 連携しているアプリ: 一覧と取り消し。
- Kosensai ID の管理 > 連携アプリ（`/admin/apps`）: 登録・無効化・削除の申請（二者承認）、承認後の秘密の取り出し（申請した本人だけ・一度だけ・24時間）。API と承認の記録が Kosensai ID にあるため、KOS の画面には置かない。

## 8. 監査

クライアントの登録・変更・無効化、シークレットの再発行、鍵の作成・切り替え・緊急更新、同意・取り消し、リフレッシュトークンの再利用の検知、Back-Channel Logout の失敗。

## 9. 受け入れ基準

- OpenID の適合性テスト（Basic OP、Config OP）に通る。
- PKCE なし・`plain`・`redirect_uri` の不一致・PAR なしの機密クライアントの要求が拒否される。
- 認可コードの2回目の使用で、最初に出したトークンが失効する。
- リフレッシュトークンの再利用で、その系列のトークンがすべて失効する。
- DPoP の証明を別の鍵で作ると、トークンが使えない。
- 人を停止すると、RP に Back-Channel Logout が届く（モックの RP で確認）。
- `acr_values=aal2` の要求で、TOTP を持つがパスキーのない人に TOTP が求められる。
- 2つ目の確認を登録していない人（管理者も一般の人も）は、一つの要素（aal1）でも認可コードを受け取る（2つ目の確認は任意・03-FR-62）。認可要求の `acr_values=aal2` を満たさないセッションは、ログインの画面から2つ目の要素でログインし直す（06-FR-07）。

## 10. 未決事項

- IdP のライブラリの最終決定（計画書 §14-2）。
- 最初につなぐ RP（投票・カタログを別アプリに切り出すか、公式サイトの管理画面か）。

## KOS との契約

KOS（`services/system`）と Kosensai ID（`services/accounts`）のあいだの約束。KOS 側・Kosensai ID 側の両方の実装がこれに従う。

### 1. 呼び出しの認証

KOS は、サービスの token（client_credentials + private_key_jwt）で呼ぶ。スコープは用途ごと。

| スコープ                                           | 用途                                                                 |
| -------------------------------------------------- | -------------------------------------------------------------------- |
| `accounts:account.provision`                       | 人の作成・更新・停止・再開・退会、休眠の一覧（`retained`）           |
| `accounts:buddycom.sync`・`accounts:buddycom.read` | Buddycom の同期と、ログインの記録（2026-12-26 に廃止。SPEC-08 冒頭） |

### 2. 権限が上の印（elevated）は取りやめた（2026-12-22）

- KOS は権限が上の印を Kosensai ID に送らない。`PUT /api/v1/internal/accounts/{personId}/elevated`・スコープ `accounts:account.elevated`・KOS のトリガーと同期は、すべて廃止した。
- 理由: 2つ目の確認（認証アプリ・リカバリーコード）は、管理者にも一般の人にも任意になった（SPEC-03 03-FR-62）。KOS の役割で方針を変えることはしない。

### 3. 人の作成と更新

- `PUT /api/v1/internal/accounts/{personId}`、本文 `{"email", "displayName"}`（scope `accounts:account.provision`）。KOS が作った人を、同じ id で Kosensai ID に作る。既にあれば、メールと表示名を更新する。
- 作られた人は、同じメールアドレスで Microsoft でログインすると結び付く（一致の規則は SPEC-03 03-FR-23）。

### 4. 登録チケット（signup ticket）

KOS が「この属性で人を作る」と保証する招待を、Kosensai ID に伝える仕組み。Microsoft で初めてログインした人が、KOS の招待の内容（所属・役割など）を受け取るために使う。

**形式（JWT。JWS）**

| 部分     | 値                                                                                                                  |
| -------- | ------------------------------------------------------------------------------------------------------------------- |
| 署名     | KOS のサービスの鍵（`SYSTEM_SERVICE_KEY` の ES256。KOS のクライアントの登録の JWKS に公開鍵がある）。`kid` を付ける |
| `iss`    | KOS のクライアント ID（`SYSTEM_SERVICE_CLIENT_ID`）                                                                 |
| `sub`    | `iss` と同じ値                                                                                                      |
| `aud`    | Kosensai ID の発行者（`ACCOUNTS_ISSUER`）、または `accounts-signup`                                                 |
| `exp`    | 今から15分以内（これより先は拒否）                                                                                  |
| `iat`    | 発行時刻                                                                                                            |
| `jti`    | 一意な値（UUID）。一度だけ使える（同じ `jti` は二度目を拒む）                                                       |
| `invite` | KOS の招待コードの id（コードそのものではない）（文字列。200字以内）                                                |

**送り方**: KOS は、認証つきの PAR（`POST /api/v1/oauth2/par`。`client_assertion` で認証）のフォームに `signup_ticket` として入れる。ブラウザの遷移（PAR を通さない認可の要求）に入れると拒まれる。PAR に成功したら、返った `request_uri` で認可のページへ送る。

**受理の条件**: 認証に通った KOS のクライアントが、機密・第一者（first_party）・private_key_jwt であること。上の署名・`iss`・`sub`・`aud`・`exp`・`jti` の条件をすべて満たすこと。

**結果**: 受理されると、その認可の要求に招待の id が付く。ログインが Microsoft で行われ、一致する人がいなければ、Kosensai ID が人を作る（有効・Microsoft の連携つき・メールと表示名は Entra から）。

### 5. ID トークンのクレーム `kosensai_signup`

- 入る条件: 登録チケットつきの認可要求で、ログインがそのチケットの招待で行われたとき（新しく作ったか、既にいた人かを問わない）。
- 値: 招待の id（文字列）。このクレームがなければ、招待はない。
- KOS は、ID トークンの署名（JWKS）と `aud`（KOS のクライアント ID）を検査したうえで、この値の招待について初期の属性（所属・役割）を当てる。

### 6. エラー

| 場所                   | 条件                                                                   | 応答                                                                                            |
| ---------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| PAR                    | 登録チケットが無効（署名・`iss`・`aud`・期限・使用済み・クライアント） | 400 `application/problem+json`、`type` が `signup-ticket-invalid`、`error` が `invalid_request` |
| PAR                    | クライアント認証の失敗                                                 | 401 `invalid_client`（RFC 6749）                                                                |
| PAR                    | 登録チケットがブラウザの遷移で来た                                     | 400 `invalid_request`                                                                           |
| 認可（ログインの画面） | Microsoft で、一致する人がいない・チケットがない                       | 人は作られない。画面は「ログインできませんでした」（`/login?error=login_failed`）               |
| 内部 API               | 人がない                                                               | 404                                                                                             |

### 7. 廃止したもの

- 人ごとの登録の URL（`POST /api/v1/internal/accounts/{personId}/registration`）は廃止した。KOS の招待の受け取りは、人の作成（上の 3）のあと、Kosensai ID のログインの入口（KOS の `/api/v1/auth/login`）を返す。
- メールのワンタイムコードは廃止した。
- 権限が上の印（elevated）と、その送信（`PUT …/elevated`・`hr accounts sync-elevated`）は取りやめた（2026-12-22。上の 2）。
