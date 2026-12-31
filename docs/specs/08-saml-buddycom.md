# SPEC-08 SAML IdP（Buddycom）

> **2026-12-28 の決定:** KOS は Buddycom のパスワードの配布だけを行う。割り当て・許可・枠・担当者・グループと階層・CSV の作成と反映・非常時の CSV は廃止した（この文書のその部分は過去の要件）。執行部・放送部の所属は「ユーザー」の画面で付け、KOS にログインできるかはユーザーごとに決める。手順は docs/manual/admin/licenses.md。

> **2026-12-26 の決定**: Buddycom では SAML を使わない。ログインは初期パスワード（SPEC-16）で、ログイン ID は常に `<ID>@nara-k.ac.jp`。KOS から Kosensai ID への Buddycom の利用の許可の同期（`hr buddycom sync-accounts`）も、最近のログインの表示も廃止する。IdP の機能（SAML の SP の登録・鍵・メタデータ）は Kosensai ID に残す（別の用途のため）。非常時の CSV は残す。
> 08-FR-20〜25・28・34・60 と §9・§10 は Buddycom には使わない（過去の要件として本文に残す）。割り当て・許可・枠（08-FR-26・27・29〜33）は、「Buddycom への反映」の CSV と、本人のログイン情報の表示の条件として続ける。以下の本文は、この決定より前の記録。テナント名・NameID の記述も、この決定で置き換えられる。

- 計画書: §4-8 / フェーズ: P5（本番での有効化は「導入の判断」を満たした年の9月上旬まで） / 依存: SPEC-03, SPEC-05, SPEC-16（Buddycom 配布）
- 共通の約束: [README](README.md) §2

## 1. 目的

Buddycom の「SAML 認証連携」に、このアプリを IdP としてつなぎ、スタッフ・教員・共用機が、このアプリのアカウント（パスキーなど）で Buddycom アプリにログインできるようにする。初期パスワードの配布をやめる。

## 2. 範囲

**含む**: SAML 2.0 IdP（SP から始まるログイン）、メタデータ、SP の登録、Buddycom ID の割り当て（本人・教員・共用）、ID の選択画面、署名鍵と証明書の管理、停止時の案内、非常時のパスワード CSV、テナント移行の手順、導入の判断。

**含まない**: IdP から始まるログイン（無効）、Single Logout（Buddycom の説明にない）、Buddycom コンソールへのログイン（SAML を使わない）、トークのグループ分け（SPEC-16 の CSV 出力とコンソール）。

## 3. 前提（Buddycom 側の仕様）

| 項目                 | 値・内容                                                                                                          |
| -------------------- | ----------------------------------------------------------------------------------------------------------------- |
| ログインの流れ       | Buddycom アプリで `<ID>@<テナント名>` を入力 → IdP の画面 → 応答 → ユーザーがいなければ自動作成（JIT）            |
| 有効範囲             | テナント全体。全ユーザーが SAML になる                                                                            |
| 公式サポートの IdP   | AD FS、Google Workspace のみ（このアプリはサポート外。§10 で判断）                                                |
| ドメインの制約       | IdP で使うドメインとテナント名が一致すること                                                                      |
| ACS URL              | `https://buddycom-dispatch.science-arts.com/samllogin/`                                                           |
| SP の Entity ID      | `Buddycom`                                                                                                        |
| NameID               | メールアドレス形式（`urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress`）                                    |
| コンソールの設定項目 | 既定の階層、既定のグループ、IdP のメタデータ（XML）、属性のマッピング（ユーザー表示名・部署名・役職名・電話番号） |

**テナント名は `nara-kosensai.com` に変更する。** NameID は常に `<ID>@nara-kosensai.com`（例: `11401@nara-kosensai.com`）。デプロイ先（`hr.nara-kosensai.com`）は変えない。

## 4. 機能要件

### 4-1. プロトコル

| ID       | 要件                                                                                                                                                                                                                                                                                                | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 08-FR-01 | `GET /saml/sso`（HTTP-Redirect）と `POST /saml/sso`（HTTP-POST）で `AuthnRequest` を受け、ログイン後に HTTP-POST（自動送信のフォーム）で `Response` を ACS に返す                                                                                                                                   | 必須 |
| 08-FR-02 | `GET /saml/metadata` で IdP のメタデータを返す。中身: `entityID`（`https://hr.nara-kosensai.com/saml/metadata`）、`SingleSignOnService`（Redirect・POST）、署名用の証明書、`NameIDFormat`（emailAddress）、`WantAuthnRequestsSigned="false"`                                                        | 必須 |
| 08-FR-03 | IdP から始まるログイン（要求のない応答）は出さない                                                                                                                                                                                                                                                  | 必須 |
| 08-FR-04 | SP は登録制。`Issuer` が登録の Entity ID と一致し、`AssertionConsumerServiceURL`（あれば）が登録の ACS URL と完全一致（末尾の `/` を含む）すること。なければ登録の ACS URL を使う                                                                                                                   | 必須 |
| 08-FR-05 | `AuthnRequest` に署名があれば、登録した SP の証明書で検証する。署名がないことは許す（Buddycom は署名しないと考える）                                                                                                                                                                                | 必須 |
| 08-FR-06 | `AuthnRequest` の `IssueInstant` が ±5分以内、`ID` は10分間の重複を拒否する                                                                                                                                                                                                                         | 必須 |
| 08-FR-07 | `Response` と `Assertion` の両方に署名（RSA-SHA256、2048ビット以上、正規化は exc-c14n）。設定で「アサーションだけ」に切り替えられる                                                                                                                                                                 | 必須 |
| 08-FR-08 | アサーションに `Issuer`・`Subject`（NameID、`SubjectConfirmationData` に `InResponseTo`・`Recipient`=ACS・`NotOnOrAfter`=5分後）・`Conditions`（`NotBefore`、`NotOnOrAfter`、`AudienceRestriction`=`Buddycom`）・`AuthnStatement`（`AuthnInstant`、`SessionIndex`、`AuthnContextClassRef`）を入れる | 必須 |
| 08-FR-09 | 同じ `AuthnRequest` の ID への応答は1回だけ                                                                                                                                                                                                                                                         | 必須 |
| 08-FR-10 | `AuthnContextClassRef` は、パスキーなら `urn:oasis:names:tc:SAML:2.0:ac:classes:...` の中から適切なもの（既定は `unspecified`。Buddycom が値を見ないなら固定でよい）                                                                                                                                | 任意 |
| 08-FR-11 | XML は `crewjam/saml` と `russellhaering/goxmldsig` で扱い、自前で署名を組まない。DTD・外部実体を拒否する                                                                                                                                                                                           | 必須 |

### 4-2. 属性

| 属性名        | 中身                                                                                                                  | 強さ |
| ------------- | --------------------------------------------------------------------------------------------------------------------- | ---- |
| `displayName` | ID の表示名。本人の ID は人の表示名（年度の表示名の規則があれば、それに従う）。教員・共用の ID は割り当てで決めた名前 | 必須 |
| `department`  | 実行委員の部門・課（例: 総務部警備課）。教員・共用の ID は割り当てで決めた値                                          | 必須 |
| `title`       | 役職（例: 委員長・部長）。なければ属性を出さない                                                                      | 必須 |
| 電話番号      | **出さない**（コンソールのマッピングも空欄）                                                                          | 必須 |

### 4-3. 誰に応答を返すか

| ID       | 要件                                                                                                                                                                                                                                                                                                                                                                                                                     | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 08-FR-20 | 次をすべて満たす人にだけ応答を返す: アカウントが有効、使ってよい Buddycom ID（割り当て）がある、Buddycom の配布期間（SPEC-16 の `buddycom_periods`）に入っている                                                                                                                                                                                                                                                         | 必須 |
| 08-FR-21 | 満たさない人には IdP の画面で理由（「Buddycom の ID が割り当てられていません」など）を出し、応答は返さない（SAML の失敗応答も返さない。Buddycom アプリ内でやり直せるようにする）                                                                                                                                                                                                                                         | 必須 |
| 08-FR-22 | 使ってよい ID が2つ以上なら、ID の選択画面を出す。`AuthnRequest` の `Subject`/`NameID` か、`login_hint` に相当する値があれば、それを既定の選択にする                                                                                                                                                                                                                                                                     | 必須 |
| 08-FR-23 | 選択画面と確認画面に「`11401@nara-kosensai.com` として Buddycom にログインします」と、使う ID をはっきり出す                                                                                                                                                                                                                                                                                                             | 必須 |
| 08-FR-24 | 共用（`shared`）の ID でのログインは、そのセッションの `aal` が2（パスキーか TOTP）であることを求める。満たさなければステップアップ（SPEC-03）。個人（`personal`・`teacher`）の ID は、一つの要素（aal1）でも応答を返す（2つ目の確認は任意。SPEC-03 03-FR-62。2026-12-22 の決定）                                                                                                                                        | 必須 |
| 08-FR-25 | IdP の画面は Buddycom アプリ内のブラウザで開く。パスキー・Microsoft・Google・GitHub のログインが使えること（使えないときは、認証アプリ（TOTP）での2つ目の確認を含めて方針を決め直す。メールのコードは使わない）を iOS・Android の実機で確かめる                                                                                                                                                                          | 必須 |
| 08-FR-26 | SAML で応答を返すのは、KOS 側の管理者が Buddycom の利用を明示的に許可した割り当てだけ。学籍番号による自動の結び付けは ID の持ち主を決めるだけで、利用の許可ではない（ライセンスの消費を防ぐため。2026-12-20 の決定）                                                                                                                                                                                                     | 必須 |
| 08-FR-27 | 執行部（SPEC-10 10-FR-55）・放送部の人も、実行委員と同じく学籍番号の個人の ID（`personal`）で SAML でログインできる。管理者の明示の許可（08-FR-26）と配布期間（08-FR-20）は同じに求める（2026-12-22 の決定）                                                                                                                                                                                                             | 必須 |
| 08-FR-28 | 兼務の人（実行委員と執行部・放送部）も、個人の ID は一つ・割り当ては一件。SAML の属性は 10-FR-59 のとおり（部門は実行委員の部門、なければ所属の名前。役職は実行委員の役職、なければ利用者の登録の役職。空の役職は出さない）。利用者の登録を変えたときは、次の同期（`hr buddycom sync-accounts`）で Kosensai ID へ渡す（2026-12-22 の決定）                                                                               | 必須 |
| 08-FR-29 | 使う枠（ライセンスをどの所属の枠で数えるか）は、一人の割り当てに一つだけ決める。既定は高実 > 執行部 > 放送部（所属の優先）で、システムの管理者は変えられる。承認は、その枠（SPEC-16 16-FR-15）の中でだけできる。枠を超える承認は `409 buddycom-quota-exceeded` で止める。承認と取り消しは、システムの管理者か、使う枠の担当者（10-FR-63）だけ。ほかの所属の割り当てを承認する担当者は、`403` になる（2026-12-22 の決定） | 必須 |

### 4-4. Buddycom ID の割り当て

| ID       | 要件                                                                                                                                                    | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 08-FR-30 | Buddycom ID（`@` より前）を種類つき（`personal`・`teacher`・`shared`）で持つ                                                                            | 必須 |
| 08-FR-31 | 学生の `personal` の ID は、学籍番号で人と自動で結び付ける（既存の `buddycom_accounts` からの移行）                                                     | 必須 |
| 08-FR-32 | `teacher`・`shared` の ID は、管理者が人に期間つきで割り当てる（理由を記入）。共用の割り当ては部門の長（`dept_lead`）もできる（自部門の共用 ID に限る） | 必須 |
| 08-FR-33 | CSV の取込（SPEC-16）は、教員・共用の行も保存する。パスワードの列は SAML の有効化後は取り込まない                                                       | 必須 |
| 08-FR-34 | 人の詳細画面に、その人が使ってよい Buddycom ID と、最近のログイン（日時・ID）を出す                                                                     | 推奨 |

### 4-5. 鍵と証明書

| ID       | 要件                                                                                                                                                                       | 強さ |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 08-FR-40 | SAML の署名鍵（RSA 3072）は OIDC の鍵とは別に持ち（`signing_key.use='saml'`）、自己署名の証明書（有効3年）を付ける                                                         | 必須 |
| 08-FR-41 | 証明書の期限の30日前・7日前に管理者に通知する（SPEC-12）                                                                                                                   | 必須 |
| 08-FR-42 | 鍵の更新は「次の鍵の作成 → 新しいメタデータのダウンロード（新旧を並べたもの・新だけのもの）→ コンソールへの反映 → 切り替え」の手順を管理画面で案内する。切り替えは二者承認 | 必須 |

### 4-6. 停止と非常時

| ID       | 要件                                                                                                                                                                                                                           | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 08-FR-50 | 人を停止したとき・割り当てを外したときに、SAML では Buddycom のログイン済みのアプリは切れないことと、コンソールで止める対象の Buddycom ID を、停止画面に出す                                                                   | 必須 |
| 08-FR-51 | 非常時用に、既存の配布機能（SPEC-16）で **パスワード付きの一括登録 CSV**（templateVersion=4.0）を作れる。作成は管理者・二者承認、ファイルは `crypto.Envelope`（`buddycom` 鍵）で暗号化して保存し、ダウンロードを操作履歴に残す | 必須 |
| 08-FR-52 | 会期中は IdP を2つ以上のレプリカで動かし、`/saml/metadata` と SSO の合成監視を1分ごとに行う（SPEC-19）                                                                                                                         | 必須 |

### 4-7. 配布機能の変更

| ID       | 要件                                                                                                                                                              | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 08-FR-60 | 設定 `buddycom.saml_enabled` が真のとき、配布のカードは初期パスワードの代わりに「このアプリのアカウントでログインできます。ID は `<ID>@nara-kosensai.com`」と出す | 必須 |
| 08-FR-61 | 配布期間の設定は「Buddycom へのログインを許す期間」として残す                                                                                                     | 必須 |

## 5. データモデル

```sql
CREATE TABLE saml_sp (
  id uuid PRIMARY KEY,
  entity_id text UNIQUE NOT NULL,          -- 'Buddycom'
  acs_url text NOT NULL,                   -- 完全一致で照合
  name_id_format text NOT NULL,
  sign_response boolean NOT NULL DEFAULT true,
  sign_assertion boolean NOT NULL DEFAULT true,
  sp_cert_pem text,                        -- AuthnRequest の署名検証用（任意）
  disabled_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE saml_request_seen (sp_id uuid, request_id text, seen_at timestamptz NOT NULL,
  answered_at timestamptz, PRIMARY KEY (sp_id, request_id));          -- 10分で掃除

CREATE TABLE buddycom_identity (
  id uuid PRIMARY KEY,
  user_id text UNIQUE NOT NULL,            -- '@' より前。'11401' 'misaki' 'kosensai1'
  kind text NOT NULL CHECK (kind IN ('personal','teacher','shared')),
  display_name text NOT NULL,              -- PII
  department text, title text,
  student_number text,                     -- PII。personal のときの自動結び付け用
  owner_department_id uuid,                -- shared のときの管理部門
  legacy_id text,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE buddycom_grant (
  id uuid PRIMARY KEY,
  identity_id uuid NOT NULL REFERENCES buddycom_identity,
  person_id uuid NOT NULL REFERENCES person,
  valid_from timestamptz NOT NULL, valid_until timestamptz,
  reason text, granted_by uuid NOT NULL,
  revoked_at timestamptz,
  UNIQUE (identity_id, person_id, valid_from)
);
CREATE TABLE buddycom_login (            -- 発行・拒否の記録（操作履歴とは別に、画面表示用）
  id uuid PRIMARY KEY, person_id uuid, identity_id uuid,
  result text NOT NULL CHECK (result IN ('issued','denied')), reason text,
  session_id uuid, at timestamptz NOT NULL DEFAULT now()
);
```

テナント名・ドメイン（`nara-kosensai.com`）は `settings` の `buddycom.tenant_domain` に持つ。

## 6. API・エンドポイント

| メソッド・パス                                 | 説明                                        | 認可                                    |
| ---------------------------------------------- | ------------------------------------------- | --------------------------------------- |
| `GET`/`POST /saml/sso`                         | SSO（ログイン画面・ID 選択画面に遷移）      | 公開                                    |
| `GET /saml/metadata`                           | IdP のメタデータ                            | 公開                                    |
| `GET /api/v1/me/buddycom`                      | 自分が使ってよい ID の一覧                  | `self`                                  |
| `GET /api/v1/admin/buddycom/identities`        | ID の一覧（種類・割り当て・最近のログイン） | `admin`                                 |
| `POST /api/v1/admin/buddycom/identities`       | ID の作成（教員・共用）                     | `admin`                                 |
| `POST /api/v1/buddycom/identities/{id}/grants` | 割り当て                                    | `admin`、`dept_lead(D)`（自部門の共用） |
| `DELETE /api/v1/buddycom/grants/{id}`          | 割り当ての取り消し                          | 同上                                    |
| `GET`/`PUT /api/v1/admin/saml/sps/{id}`        | SP の登録・変更                             | `admin` + 二者承認                      |
| `POST /api/v1/admin/saml/keys:rotate`          | 鍵の更新（段階つき）                        | `admin` + 二者承認                      |
| `POST /api/v1/admin/buddycom/emergency-csv`    | 非常時のパスワード CSV の作成               | `admin` + 二者承認、`x-step-up`         |

## 7. 画面

- **ID の選択画面**（SSO の途中）: 使ってよい ID のカード（ID、種類、表示名）。共用の ID は「共用機」の印。
- **確認画面**: 「`<ID>@nara-kosensai.com` として Buddycom にログインします」と「続ける」。
- **拒否画面**: 理由と、問い合わせ先（総務部）。
- **管理 > Buddycom**: ID の一覧・割り当て、非常時 CSV、配布期間。
- **Kosensai ID の管理 > SAML と署名鍵**（`/admin/saml`）: 接続先（SP）の一覧・登録・無効化の申請、署名鍵の一覧と期限、「次の鍵を作る」「切り替えを申請」「準備中の鍵を捨てる」、メタデータのダウンロード（現役と準備中・準備中だけ）。登録・変更と切り替えは二者承認。SAML の設定は KOS ではなく Kosensai ID に置く。

## 8. 監査

SAML の応答の発行（人・使った ID・SP・`aal`）、拒否（理由）、共用 ID でのログイン、割り当ての作成・取り消し、SP の変更、鍵の作成・切り替え、非常時 CSV の作成・ダウンロード。

## 9. テナント移行の手順（運用）

1. 1〜3月に、サイエンスアーツにテナント名の `nara-kosensai.com` への変更を依頼する。
2. 古いユーザー（`<ID>@nara-k.ac.jp`）をコンソールで消す（または新しいテナントにして、古いテナントを解約する）。Buddycom 側のデータ（ユーザー・グループ・トーク履歴）は引き継がない。
3. コンソールで SAML の設定を追加する: 既定の階層、既定のグループ（全体連絡用）、`/saml/metadata` から落としたメタデータ、属性のマッピング（`displayName`・`department`・`title`、電話番号は空欄）。
4. ユーザーは各自の初回ログインで作られる。グループ分けは CSV の出力（パスワードの列は空）かコンソールで整える。
5. 全員の端末で `<ID>@nara-kosensai.com` でログインし直す。新しい ID はホームの案内に出す。
6. コンソールの管理者アカウントに2段階認証を設定する。

## 10. 導入の判断

次をすべて満たしたときだけ、本番のテナントで有効にする（`buddycom.saml_enabled`）。満たさなければ、今のパスワードの配布を続ける。

1. サイエンスアーツから、汎用の SAML 2.0 IdP で使ってよいとの回答を得る。
2. テナント名を `nara-kosensai.com` に変え、作り直す（§9）。
3. 検証用のテナントで、学生・教員・共用の ID のログイン、自動作成、拒否、署名の更新を確かめる。
4. 非常時にパスワードでのログインに戻す手順（08-FR-51）を確かめる。
5. 会期の2か月前（9月上旬）までに本番で有効にし、全スタッフが一度ログインできることを確かめる。

## 11. 受け入れ基準

- 検証用のテナントで、学生（本人の ID）・教員・共用の ID で Buddycom アプリにログインでき、初回はユーザーが自動作成され、表示名・部署名・役職名が入る。
- 割り当てのない人、停止中の人、配布期間外の人には応答が返らない。
- `AuthnRequest` の ACS URL が登録と1文字でも違うと拒否される。同じ要求 ID への2回目の応答が出ない。
- 署名の包み替え（XSW）、署名の除去、別の鍵での署名、コメントを挟んだ NameID の改ざんのテストケースが、SP 側の検証ライブラリ（テスト用の SP）で失敗する。
- 共用の ID を TOTP もパスキーもない人が選ぶと、ステップアップが求められる。
- 非常時の CSV を作ると、パスワード付きの templateVersion=4.0 の CSV ができ、その作成とダウンロードが操作履歴に残る。

## 12. 未決事項（サイエンスアーツへの確認）

- サポート外の IdP を使ってよいか、問題があったときの対応範囲。-> OK
- 「ドメインとテナント名の一致」が NameID のドメインと IdP のドメインのどちらを指すか。テナント名を `nara-kosensai.com` に変えられるか。-> OK
- 属性は作成時だけ使うか、ログインのたびに上書きするか。
- メタデータに複数の証明書を並べられるか。SAML の設定を複数持てるか（「追加」ボタン）。-> YES
- Response への署名を受け付けるか。-> YES
- `AuthnRequest` に、アプリで入力された ID が入るか。-> YES
- Buddycom アプリのセッションがどれだけ続くか。 -> 無制限
- 非常時にテナントの SAML を切れるか（自分で切れるか、どれくらいで戻るか）。-> YES
- 検証用のテナントを用意してもらえるか。-> YES
