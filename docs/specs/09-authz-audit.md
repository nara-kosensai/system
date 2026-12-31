# SPEC-09 認可と操作履歴

- 計画書: §9-3, §9-6 / フェーズ: P1〜P2 / 依存: SPEC-01
- 共通の約束: [README](README.md) §2

## 1. 目的

「この教員はこの団体の担当」「この人はこの団体の代表者」のような **関係** に基づく認可（ReBAC）を `authz` モジュールに集め、呼び忘れをビルドで防ぐ。データベースでも RLS で多層に守る。あわせて、改ざんを検知できる操作履歴を用意する。

## 2. 範囲

**含む**: 主体・操作・資源のモデル、ポリシーの表、`authz.Check` と一覧の絞り込み、`x-authz` のコード生成と検査、RLS、全エンドポイント × 全ロールの表テスト、操作履歴（ハッシュの連鎖）、操作履歴の閲覧規則。

**含まない**: 二者承認とステップアップの仕組み（SPEC-03。ここでは `x-step-up` との組み合わせだけ）。

## 3. モデル

- **主体（Subject）**: 人（`person_id`）とセッションの属性（`aal`・`amr`・管理者フラグ）。OIDC のアクセストークンで来た場合はクライアントとスコープも持つ。
- **資源（Resource）**: 種類と ID（`participation:<id>`、`submission:<id>`、`department:<id>` など）。
- **関係（Relation）**: 台帳（SPEC-10）から導かれる。保存はせず、各モジュールの `port` が答える。

| 関係（README のロール名）         | 導出元                                                           |
| --------------------------------- | ---------------------------------------------------------------- |
| `admin`                           | `person.is_admin`（二者承認で付与。`admin_since` を記録）        |
| `staff`                           | 当年度の `staff_assignment` がある                               |
| `dept_member(D)` / `dept_lead(D)` | 当年度の `staff_assignment`（部門 D、役職が部長・課長なら lead） |
| `owner_dept(P)`                   | 参加 P の所管部門の `dept_member`                                |
| `org_rep(P)` / `org_member(P)`    | 参加 P の `membership`（代表者なら rep）                         |
| `advisor(P)`                      | 参加 P の担当教員                                                |
| `school_officer`                  | 学生主事・主事補（`person.school_role`）                         |
| `self`                            | 資源の持ち主が本人                                               |

## 4. 機能要件

### 4-1. ポリシーと検査

| ID       | 要件                                                                                                                                                               | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 09-FR-01 | ポリシーは Go のコードで宣言的な表として書く: `action → []Rule`。`Rule` は関係の組み合わせ（OR / AND）と除外条件（例: `not org_member(P)`）                        | 必須 |
| 09-FR-02 | `authz.Check(ctx, subject, action, resource) error` をすべてのユースケースの入り口で呼ぶ。拒否は `ErrForbidden`（理由のコードつき）                                | 必須 |
| 09-FR-03 | 一覧は `authz.Filter(ctx, subject, action, kind) (sqlFragment, args)` で SQL の WHERE に絞り込みを入れる。取得してから捨てる形にしない                             | 必須 |
| 09-FR-04 | OpenAPI の各操作に `x-authz: { action, resource: "<パスパラメータ名>" }` か `x-authz: public` を必須にする。コード生成で、宣言のない操作があればビルドを失敗させる | 必須 |
| 09-FR-05 | `x-step-up: { within: "5m", aal: 2 }` を宣言した操作は、ミドルウェアで最近の再認証を確かめる（SPEC-03）                                                            | 必須 |
| 09-FR-06 | 拒否は、資源の存在を隠すべきもの（他団体の提出など）は 404、それ以外は 403（problem+json `forbidden`）。                                                           | 必須 |
| 09-FR-07 | 関係の判定は1リクエスト内でキャッシュする（同じ関係を何度も引かない）                                                                                              | 推奨 |
| 09-FR-08 | OIDC のアクセストークンで来た要求は、ポリシーの結果とスコープの両方を満たす必要がある                                                                              | 必須 |

### 4-2. 主なポリシー（抜粋）

| 操作                         | 許可                                                                                                   |
| ---------------------------- | ------------------------------------------------------------------------------------------------------ |
| `participation:read`         | `admin`、`staff`、`org_member(P)`、`advisor(P)`、`school_officer`                                      |
| `participation:update`       | `admin`、`owner_dept(P)`、`org_rep(P)`（状態が 応募中・準備中 のとき、項目を限る）                     |
| `membership:manage`          | `admin`、`owner_dept(P)`、`org_rep(P)`                                                                 |
| `submission:edit`            | `org_member(P)`（状態が 下書き・差し戻し）                                                             |
| `submission:submit`          | `org_rep(P)`、または要件で許可された役割                                                               |
| `submission:review`          | 今の段の役割を持つ（担当教員の段は `advisor(P)`）。利益相反の除外はしない（2026-12-19 に不要と決めた） |
| `submission:revoke_approval` | `admin` + 二者承認                                                                                     |
| `sensitive:read`（健康情報） | `owner_dept(P)` のうち要件で指定された人、`school_officer` + `x-step-up` + 理由の記録                  |
| `audit:read`                 | `admin`（`admin_since` 以降の記録だけ）、`self`（自分に関する記録）                                    |
| `buddycom:grant`             | `admin`、`dept_lead(D)`（自部門の共用 ID）                                                             |
| `stage:sheet:review`         | `dept_member(放送部担当)`・`owner_dept(P)`（企画部）                                                   |

全体の表は `services/system/internal/authz/policy.go` を正とし、この表は説明のための抜粋とする。

### 4-3. RLS

| ID       | 要件                                                                                                                                                      | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 09-FR-20 | 団体のデータ（`submission`、`revision`、`file_object`、`membership`、`setting_sheet` など）に RLS を有効にする（`FORCE ROW LEVEL SECURITY`）              | 必須 |
| 09-FR-21 | アプリはトランザクションごとに `SET LOCAL app.person_id`・`app.is_staff`・`app.is_admin` を設定する（`tx.Runner` で自動）。設定のない接続では何も見えない | 必須 |
| 09-FR-22 | RLS のポリシーは「本人が所属する参加」「スタッフ」「担当教員」の粗い範囲だけを表す。細かい判定はアプリの `authz` が行う                                   | 必須 |
| 09-FR-23 | ジョブ・移行は RLS を迂回する別のロール（`app_worker`）を使い、迂回したことを操作履歴に残す                                                               | 必須 |

```sql
ALTER TABLE submission ENABLE ROW LEVEL SECURITY;
ALTER TABLE submission FORCE ROW LEVEL SECURITY;
CREATE POLICY submission_visible ON submission USING (
  current_setting('app.is_staff', true)::boolean
  OR EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = submission.participation_id
             AND m.person_id = current_setting('app.person_id', true)::uuid AND m.left_at IS NULL)
  OR EXISTS (SELECT 1 FROM participation_advisor a WHERE a.participation_id = submission.participation_id
             AND a.person_id = current_setting('app.person_id', true)::uuid)
);
```

### 4-4. 表テスト

| ID       | 要件                                                                                                                                                                                                                                          | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 09-FR-30 | OpenAPI の全操作 × 代表的な主体（未ログイン、一般の人、別団体の構成員、構成員、代表者、担当教員、所管部門のスタッフ、別部門のスタッフ、管理者）の期待結果の表を `authz/testdata/matrix.yaml` に持ち、統合テストで実際の HTTP を叩いて確かめる | 必須 |
| 09-FR-31 | 新しい操作を足したのに表に行がなければ、テストが失敗する                                                                                                                                                                                      | 必須 |

### 4-5. 操作履歴

| ID       | 要件                                                                                                                                                                               | 強さ |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 09-FR-40 | `audit.Record(ctx, Event)` で記録する。業務のトランザクションと同じトランザクションで書く                                                                                          | 必須 |
| 09-FR-41 | 記録の項目: 時刻、主体（人・セッション・クライアント）、操作、資源、結果（成功・拒否）、理由（必要な操作）、要求の ID、IP（短縮）、変更の要約（変更前後の項目名。値は PII を除く） | 必須 |
| 09-FR-42 | 改ざん検知: 各記録に `prev_hash` と `hash = SHA-256(prev_hash ‖ 正規化した本文)` を持つ。書き込みは1本の列に直列化する（アドバイザリーロック）                                     | 必須 |
| 09-FR-43 | アプリのロールには `INSERT` と `SELECT` だけを許し、`UPDATE`・`DELETE` を許さない                                                                                                  | 必須 |
| 09-FR-44 | 毎日、連鎖を検証するジョブを動かし、その日の最後のハッシュを外部（オブジェクトストレージの WORM バケット）に書く。不一致は管理者全員に通知                                         | 必須 |
| 09-FR-45 | 管理者は、自分が管理者になった日時（`admin_since`）以降の記録だけを見られる（既存の規則）。本人は自分に関する記録（ログイン、連携、自分の情報の閲覧）を見られる                    | 必須 |
| 09-FR-46 | 保存期間は5年。個人情報の自動消去（SPEC-19）でも操作履歴は消さず、PII を含まない形で残す                                                                                           | 必須 |

### 4-6. 代理操作

管理者が、任意の人として操作する。管理者の立場は使わず、代理される人の権限（RLS を含む）だけで判定する。

| ID       | 要件                                                                                                                                                                                                                                             | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 09-FR-47 | 管理者は人を選んで、その人として操作を始められる。自分自身・存在しない人・停止などで使えない人は拒む。代理操作の状態は管理者のセッションに結び付け、終了（管理者が終える）・相手の停止・管理者の権限の喪失・ログアウト・セッションの失効で終わる | 必須 |
| 09-FR-48 | 代理操作の中では、ステップアップの要る操作、代理操作の開始、二者承認、人の統合、承認の取り消しの申請、操作履歴の閲覧、AI アプリの接続、通知の購読、退会、初回確認、提出前の確認の記録を拒む（403 `impersonation-forbidden`）                     | 必須 |
| 09-FR-49 | 代理操作の中の GET 以外の操作は、管理者の操作として `identity.impersonate.act` を一件残す（操作の名前を入れる）。代理される人の名で残る個別の記録には `impersonated_by`（元の管理者）を付ける                                                    | 必須 |
| 09-FR-50 | 代理操作の開始と終了は、管理者の操作として `identity.impersonate.start`・`identity.impersonate.stop` に残す。ログアウトは管理者のセッションを失効させ、管理者の操作として残す                                                                    | 必須 |

## 5. データモデル

```sql
CREATE TABLE audit_event (
  seq bigserial PRIMARY KEY,
  id uuid UNIQUE NOT NULL,
  at timestamptz NOT NULL DEFAULT now(),
  actor_person_id uuid, actor_session_id uuid, actor_client_id text,
  action text NOT NULL, resource_kind text, resource_id text,
  result text NOT NULL CHECK (result IN ('success','denied','error')),
  reason text, request_id text, ip_prefix inet,
  changes jsonb,
  prev_hash bytea NOT NULL, hash bytea NOT NULL
);
CREATE INDEX ON audit_event (resource_kind, resource_id, at);
CREATE INDEX ON audit_event (actor_person_id, at);
CREATE TABLE audit_anchor (day date PRIMARY KEY, last_seq bigint NOT NULL, last_hash bytea NOT NULL, exported_at timestamptz);
```

## 6. API

| メソッド・パス                            | 説明                                                   | 認可                          |
| ----------------------------------------- | ------------------------------------------------------ | ----------------------------- |
| `GET /api/v1/audit-events`                | 検索（主体・資源・操作・期間）                         | `admin`（`admin_since` 以降） |
| `GET /api/v1/me/audit-events`             | 自分に関する記録                                       | `self`                        |
| `GET /api/v1/admin/audit/verify`          | 連鎖の検証結果                                         | `admin`                       |
| `GET /api/v1/me/permissions?resource=...` | 画面の出し分け用に、その資源に対して許される操作の一覧 | ログイン済み                  |

## 7. 画面

- 管理 > 操作履歴: 絞り込み、資源へのリンク、検証の状態。
- 設定 > セキュリティ > 最近の操作: 自分に関する記録。
- 各画面のボタンの出し分けは `/me/permissions` を使う（出し分けは見た目のためで、守りはサーバー側）。

## 8. 受け入れ基準

- `x-authz` のない操作を足すと `make generate` が失敗する。
- 表テストが全操作 × 全主体で通る。
- RLS: `app.person_id` を設定せずに `submission` を SELECT すると0行になる。
- 操作履歴の行を DB で直接書き換えると、日次の検証が失敗して通知が出る。
- 管理者は、管理者になる前の記録を見られない。

## 9. 未決事項

- 操作履歴の日次アンカーの保存先（WORM 対応のストレージを用意できるか。できなければ別の管理者のメールに送る）。
