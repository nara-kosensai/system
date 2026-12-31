# Microsoft Entra ID への直結の計画と手順

- 決定: 2026-12-27。自前の認証基盤（`services/accounts`、Kosensai ID）をやめ、KOS と POS を学校の Microsoft Entra ID に直接つなぐ
- 理由: 来年度以降、認証のコードを直せる人がいない可能性がある
- 見送った案: Auth0。無料の範囲ではログインの手段が実質 Microsoft だけになり、間に挟む利点が小さい

## 決めたこと

- ログインは学校の Microsoft アカウントだけにする。Google・GitHub・パスキー・認証アプリ・FedCM は使わない
- MFA は学校側で必須。KOS では MFA を確認できなくてもログインを許す
- 重い操作の前の再認証は、直前に Microsoft で認証し直したこと（`auth_time`）だけを条件にする
- 人の UUID（`person.id`）は変えない。Microsoft の `tid`・`oid` との対応を `person_microsoft` に持つ
- `AUTH_PROVIDER` で切り替える。既定は `accounts`（今のまま）。`entra` で直結になる

## 状況

**2026-12-27 に本番を `entra` に切り替えた**（KOS と POS。連携済みの5人を取り込み、残りの182人は最初のログインでメールの一致で結び付く）。accounts は切り戻しのために動かしたままにしている。

## 切り替えの前に、Entra の管理画面ですること

今の Kosensai ID が使っているアプリの登録に足す。今のリダイレクト URI は、切り戻しのために残す。

1. リダイレクト URI（種類は Web）に次の4つを足す。後の2つはログアウトの戻り先
   - `https://system.nara-kosensai.com/api/v1/auth/callback`
   - `https://pos.nara-kosensai.com/api/v1/auth/callback`
   - `https://system.nara-kosensai.com/`
   - `https://pos.nara-kosensai.com/`
2. 「トークン構成」で、ID トークンに任意の要求 `auth_time` を足す（**ないと再認証が要る操作はすべて拒否される**）。`amr` は任意
3. client secret の期限を確かめる。更新の担当者と期限を引き継ぎの資料に書く

## 本番の設定（KOS と POS の両方）

| 変数                             | 値                                                                   |
| -------------------------------- | -------------------------------------------------------------------- |
| `AUTH_PROVIDER`                  | `entra`                                                              |
| `AUTH_MICROSOFT_ENTRA_ID_ID`     | アプリケーション（クライアント）ID                                   |
| `AUTH_MICROSOFT_ENTRA_ID_SECRET` | client secret（Secret に置く）                                       |
| `ALLOWED_TENANT_IDS`             | `72fe835d-5e95-4512-8ae0-a7b38af25fc8`（学校のテナント。1つだけ）    |
| `ALLOWED_EMAIL_DOMAINS`          | `nara-k.ac.jp,nara.kosen-ac.jp`（完全一致。`*.` を書くと起動しない） |

## 切り替えの手順

1. `AUTH_PROVIDER` を変えずに、ほかの変数（上の表）を KOS と POS に入れて新しい版を出し、`hr migrate up` を流す
   （取り込みは `ALLOWED_TENANT_IDS` を使う。移行 00106 は、00105 が入った版と一緒か、その後に出す）
2. KOS と accounts の DB のバックアップを取る
3. `hr accounts import-microsoft --dry-run` で件数を見る。結び付かない人と、状態が食い違う人を先に調べる
4. `--dry-run` を外して取り込む
5. KOS と POS の `AUTH_PROVIDER` を同時に `entra` に替えて再起動し、全員をログアウトさせる:
   `UPDATE session SET revoked_at = now() WHERE revoked_at IS NULL;`（KOS の DB。POS も同じ表）
6. 管理者・一般・POS の担当でログイン、招待、再認証、ログアウトを確かめる

ステージングで同じ手順を一度通してから、本番で行う。

## テナントを変えるとき（2026-12-31 の決定）

ログイン先は `72fe835d-5e95-4512-8ae0-a7b38af25fc8`、許可するメールのドメインは `nara-k.ac.jp` と `nara.kosen-ac.jp` の2つにする（サブドメインは含まない）。人は `tid` + `oid` で見分ける。`oid` はテナントごとに違うので、テナントを変えると、全員が最初の1回だけメールの一致で今の人に結び付く（前のテナントの結び付きは残るが、その ID トークンは `tid` の検査で拒否される）。

1. 前のテナントの結び付きがある人もログインできる版（2026-12-31 以降）を、KOS と POS に先に出す
2. メールを調べる。最初の結び付けは、メール全体（@ の後ろも含む）の一致だけで行う。同じ人でも、Microsoft のメールと KOS のメールのドメインが違うと、**所属のない別の人として新しく登録される**（@ の前が同じでも結び付けない。別の人と取り違えないため）。先に KOS のメールを Microsoft のメールに合わせる

   ```sql
   -- ドメインごとの人数（2つのドメインのほかの人はログインできない）
   SELECT split_part(lower(email), '@', 2) AS domain, count(*) FROM person WHERE status = 'active' GROUP BY 1;
   -- @ の前が同じで、ドメインの違う人（二重に登録された疑い）
   SELECT split_part(lower(email), '@', 1) AS local, array_agg(email) FROM person WHERE status = 'active' GROUP BY 1 HAVING count(*) > 1;
   -- 今の結び付きのテナント
   SELECT tenant, count(*) FROM person_microsoft GROUP BY tenant;
   ```

3. 新しいテナントにアプリの登録を作り（「Entra の管理画面ですること」）、KOS と POS の `ALLOWED_TENANT_IDS`・`ALLOWED_EMAIL_DOMAINS`・`AUTH_MICROSOFT_ENTRA_ID_ID`・`_SECRET` を同時に替えて再起動する
4. 全員をログアウトさせる（前のテナントのセッションを残さない）: `UPDATE session SET revoked_at = now() WHERE revoked_at IS NULL;`

## 切り戻し

`AUTH_PROVIDER=accounts` に戻して再起動する。accounts は動かしたままにしておく。
切り替えの後に招待で入った人と、KOS で変えた停止・再開・退会は accounts に伝わっていないので、手で合わせる。

## アカウントのアイコン（Microsoft の写真）

- 権限: Microsoft Graph の `User.Read`（委任）。自分のプロフィール写真（96x96）を読むためだけに使う
- 写真はログインのときに自動で取り込む。ログインの要求は今までどおり `openid profile email` だけにし、KOS のセッションを作ったあとで、続けて `openid profile email User.Read` の要求へ進む（許可がすでにあれば画面は出ない）。ログインで `User.Read` を求めないのは、学校が同意を止めているときに全員がログインできなくなるため
- この続きの要求は一人につき一度だけ（`person_photo` に行を作って覚える）。拒んでも、管理者の承認を求める画面で止まっても、ログインは済んでいる。設定の「Microsoftアカウントのアイコンを使用する」（`GET /api/v1/auth/photo`）でやり直せる
- 写真は、その Microsoft アカウントが今の人（`person_microsoft`）に結び付いているときだけ保存する。メールでは結び付けない。写真の要求はセッションを作らず、結果（`ok`・`none`・`mismatch`・`denied`・`failed`）を `next` の `photo=` で返す（自動の取り込みでは付けない）。ログイン画面へは戻さない
- ログインの token の応答に `User.Read` があれば、続きの要求はせず、その場で写真を3秒以内で取る。取れなくてもログインは成功する（写真がなければ保存してある写真はそのまま）。自分で写真を消した人（`person_photo.auto` が false）には取り込まない
- 保存は JPEG に直したもの。JPEG と PNG だけを受け、縦横 1024px 以下（`person_photo`。退会で消す）。取得は `GET /api/v1/me/photo`（private・nosniff）。`/api/v1/me` の `photoUrl` は写真があるときだけ出す
- ほかの人の写真は `GET /api/v1/people/{id}/photo`。一覧の画面は `POST /api/v1/people/photos/lookup` で、写真のある人の URL をまとめて引く（最大200人）。見られるのは、本人・所属のある人・管理者だけ（組織図と同じ条件。ほかの人には 404）
- Entra の管理画面: API のアクセス許可に Microsoft Graph の `User.Read`（委任）。学校のテナントで同意が止められていると、写真は `photo=denied` で戻る

## 残る作業

- **年度末の休眠**: 今は accounts が休眠にしている。直結では KOS の中で行う仕組みがまだないので、次の年度末までに作る
- **メールと表示名の変更**: Microsoft 側で変わっても KOS には写らない（ログインは `oid` で引くので続けられる）

## 片付け（切り替えから1か月後）

`services/accounts`・`packages/accounts-ui`・`packages/sso` と、`AUTH_PROVIDER=accounts` の経路を消す。
accounts の DB は暗号化したバックアップを取ってから止め、操作履歴の保存期間を決める。
SAML の SP と、KOS・POS 以外の OIDC クライアントが登録されていないことを、先に本番の DB で確かめる。
