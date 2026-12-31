# SPEC-11 書類提出・承認（documents）

- 計画書: §6-1〜6-3, §6-5 / フェーズ: P4〜P5 / 依存: SPEC-09, SPEC-10, SPEC-12
- 共通の約束: [README](README.md) §2

## 1. 目的

団体が出す書類（販売届・電力使用願・物品借用書・調理従事者名簿・決算書など）を、アプリ上で提出・審査・差し戻し・承認できるようにする。団体・出演者へのアンケートも同じもので、「フォーム」として1つの機能で扱う（§4-8）。Word のコメント添削とメールでのやり取りを置き換える。

## 2. 範囲

**含む**: 様式（版管理）、要件、提出と改訂、多段の審査、項目単位のコメントと差分、締切と遅延、審査者だけが書ける項目、ファイルのアップロード・検査・変換・配信、アンケート（作成・回答・集計）。

**含まない**: 提出状況マトリクスと出力（SPEC-13）、通知の配信（SPEC-12）、専用の入力画面（セッティングシート・台本は SPEC-14・15。承認の仕組みはこの SPEC を使う）。

## 3. 用語

| 用語                 | 意味                                                                                      |
| -------------------- | ----------------------------------------------------------------------------------------- |
| フォーム             | 画面での呼び名。要件とその様式を1つにまとめて作り、公開する。書類とアンケートの区別はない |
| 様式（FormTemplate） | 入力項目の定義（JSON Schema）+ 画面の並び（UI Schema）+ 添付の定義。版ごとに固定          |
| 要件（Requirement）  | 年度 × 参加の種類（複数可。+ 条件）× 様式の版 × 締切 × 審査の段                           |
| 提出（Submission）   | 参加 × 要件ごとに1つ（構成員ごとの回答では人ごと）                                        |
| 改訂（Revision）     | 提出の中身の1版。提出・再提出のたびに増える。提出後は変えない                             |
| 審査（Review）       | 改訂に対する段ごとの判断                                                                  |

## 4. 機能要件

### 4-1. 様式

| ID       | 要件                                                                                                                                                                                                                                                                     | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 11-FR-01 | 様式の型: `form`（入力フォーム型。標準）、`file`（学校指定のファイルを添付）、`custom`（専用画面。スキーマに沿った JSON を持つ）                                                                                                                                         | 必須 |
| 11-FR-02 | `form` の項目は JSON Schema（2020-12）で定義し、UI Schema で並び・見出し・説明・入力部品を決める。表（配列のオブジェクト）、条件つきの項目（`if/then`）、添付の項目（`format: file-ref`）を使える                                                                        | 必須 |
| 11-FR-03 | 項目の拡張: `x-editableBy: reviewer`（審査者だけが書ける）、`x-prefill: <パス>`（台帳から自動で入れる。例: 団体名・代表者）                                                                                                                                              | 必須 |
| 11-FR-04 | 様式は版管理する。公開した版は変えられない（公開後の編集は、新しい版を作って差し替える。11-FR-82）。提出は作成時の版に固定する。下書きのフォームは下書きの版を使い、フォームの公開と同時に版も公開する。公開した版を使う下書き（複製など）を直すときは、新しい様式に写す | 必須 |
| 11-FR-05 | フォームの作成画面（管理者用）: 項目を部品から足し、並べ、プレビューする。JSON を書かずに作れる。JSON Schema・UI Schema の直接の編集は上級者向けに残し、画面で作れない定義（条件つきの項目など）は、画面で直しても失わない                                               | 必須 |
| 11-FR-06 | ファイルの項目に雛形のファイル（学校の Word など）を付けられる。団体がダウンロードして記入・アップロードする                                                                                                                                                             | 必須 |

### 4-2. 要件

| ID       | 要件                                                                                                                                                                                                                                                                                                | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-10 | 要件の属性: 年度、対象（参加の種類を複数選べる: 模擬店・展示・企画など。追加の条件＝参加の追加項目の答え。種類が1つのときだけ。公開後は外すことだけできる。例: 調理ありの模擬店だけ）、様式の版、必須か、受付開始・締切、締切後の扱い（受け付けて遅延の印・受け付けない）、提出できる役割、審査の段 | 必須 |
| 11-FR-11 | 審査の段: 順番、担当（自由に作る担当・担当教員・主事/主事補。担当は年度をまたいで共通で、人の割り当ては年度ごとに複数人）、通過条件（1人・全員）、期限（既定は提出から3営業日。1営業日以上）                                                                                                        | 必須 |
| 11-FR-12 | 要件を前年から複製できる（日付を年度に合わせてずらす）                                                                                                                                                                                                                                              | 推奨 |
| 11-FR-13 | 要件を公開すると、対象の参加ごとに提出（未着手）を作り、受信箱に「やること」を出す（SPEC-12）                                                                                                                                                                                                       | 必須 |

### 4-3. 提出のライフサイクル

```
未着手 → 下書き → 提出済 → 審査中 → 承認済
                    ↑  ↓        ↓ ↘ 却下
           （取り下げ）下書き  差し戻し → 提出済（新しい改訂）
承認済 → 差し戻し（承認の取り消し。理由必須・二者承認）
```

| ID       | 要件                                                                                                                                | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-20 | 下書きは自動保存（入力の停止から1秒、`If-Match` で衝突を検出）。複数人で編集する場合、衝突したら差分を見せて選ばせる                | 必須 |
| 11-FR-21 | 提出時に JSON Schema で検証し、エラーは項目に出す。添付はすべて検査済み（`clean`）であること                                        | 必須 |
| 11-FR-22 | 締切後の提出は要件の設定に従い、受け付ける場合は「遅延」の印を付ける                                                                | 必須 |
| 11-FR-23 | 審査が始まる前なら、提出者は取り下げて下書きに戻せる                                                                                | 必須 |
| 11-FR-24 | 再提出は新しい改訂を作り、審査は最初の段からやり直す（設定で「差し戻した段から」も選べる）                                          | 必須 |
| 11-FR-25 | 承認後の修正は、承認の取り消し（理由・二者承認）→ 差し戻しでのみ行う                                                                | 必須 |
| 11-FR-26 | 提出の状態が変わるたびにイベント（`submission.status_changed`）をアウトボックスに出す（通知が受ける。出展可は人が決める。10-FR-31） | 必須 |

### 4-4. 審査

| ID       | 要件                                                                                                                                                                                                            | 強さ |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-30 | 審査者は自分の段の「審査待ち」を受信箱で見る。開いたときに提出は「審査中」になる                                                                                                                                | 必須 |
| 11-FR-31 | 判断: 承認・差し戻し（コメント必須）・却下（理由必須）。段の通過条件を満たしたら次の段へ                                                                                                                        | 必須 |
| 11-FR-32 | （廃止）利益相反の除外。2026-12-19 に不要と決めた。審査できるかは段の役割（11-FR-11・33）だけで決める                                                                                                           | —    |
| 11-FR-33 | 担当教員の段は、その参加の担当教員だけが審査できる                                                                                                                                                              | 必須 |
| 11-FR-34 | 審査者だけが書ける項目は、審査中に審査者が書ける。書いた内容は承認とともに改訂に記録される（団体からは読み取り専用）                                                                                            | 必須 |
| 11-FR-35 | 段の期限を過ぎたら、段の責任者に通知する（SPEC-12）                                                                                                                                                             | 必須 |
| 11-FR-37 | 審査の下書き: コメントと差し戻し・却下の理由の下書きを、改訂 × 段ごとに、その段の担当の全員で共有する（ほかの段の担当と提出者には見せない）。段が終わるとコメントの下書きを公開する。途中で一件ずつ公開もできる | 必須 |
| 11-FR-38 | 下書きのどの部分を誰が書いたかをサーバーが記録し、審査の担当と管理者に見せる。公開した後のコメントと理由にも残す                                                                                                | 必須 |
| 11-FR-39 | 提出者には、審査の側のコメントを誰が書いたかを返さない（名前も ID も。「審査者」とだけ出す）                                                                                                                    | 必須 |
| 11-FR-36 | 一括の承認は SPEC-13                                                                                                                                                                                            | —    |

### 4-5. コメントと差分

| ID       | 要件                                                                                                                                                                                                  | 強さ |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-40 | コメントは改訂 × 項目（JSON Pointer。表の行なら行の ID）に紐づく。全体へのコメントも可                                                                                                                | 必須 |
| 11-FR-41 | コメントは返信でスレッドになり、「解決」にできる。差し戻しのコメントは再提出の画面で強調する                                                                                                          | 必須 |
| 11-FR-42 | 改訂間の差分を項目単位で出す（追加・削除・変更。表は行の ID で対応付け）。添付ファイルは名前とハッシュの差。見られるのは審査の担当（どの段でも）と管理者だけで、団体には出さない（2026-12-29 の決定） | 必須 |
| 11-FR-43 | 表の行には安定した ID（UUID）を持たせ、並べ替えても差分とコメントが保たれるようにする                                                                                                                 | 必須 |

### 4-6. ファイル

| ID       | 要件                                                                                                                                                                                                                                                                                                                                                         | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 11-FR-50 | アップロードは署名付き URL で **Cloudflare R2**（S3 互換）へ直接（`POST /api/v1/files:presign` → PUT → `POST /api/v1/files/{id}/complete`）。署名の有効は5分、`Content-Length` と `Content-Type` を署名に含める。上限 20MB（音源は SPEC-14 で 50MB）。R2 のバケットは公開せず、CORS は `system.nara-kosensai.com` からの PUT だけを許す（2026-12-22 の決定） | 必須 |
| 11-FR-51 | 許可する種類: PDF、docx、xlsx、PNG、JPEG、WebP、HEIC（画像は JPEG に変換）。マクロ付き（docm・xlsm）は拒否                                                                                                                                                                                                                                                   | 必須 |
| 11-FR-52 | 完了後のジョブ: マジックバイトによる種類の判定 → 画像の EXIF の除去 → docx・xlsx の PDF 変換（Gotenberg の LibreOffice、隔離したコンテナ、ネットワークなし、60秒で打ち切り）→ サムネイル。**ウイルス検査（ClamAV）は置かない**（2026-12-22 の決定。メモリの都合。種類の判定・マクロ付きの拒否・別オリジンでの添付としての配信で守る）                        | 必須 |
| 11-FR-53 | 状態: `pending` → `scanning`（種類の判定と変換の間）→ `clean` / `rejected`（理由）。`clean` になるまで本人以外には見せず、提出もできない                                                                                                                                                                                                                     | 必須 |
| 11-FR-54 | 配信は別オリジン **`files.nara-kosensai.com`**（KOS の Pod の入口。R2 から読んで流す）から、KOS が署名した有効5分の URL で、`Content-Disposition: attachment`（プレビュー用の PDF は `inline` + `Content-Security-Policy: sandbox`）、`X-Content-Type-Options: nosniff`。R2 の署名付き URL を利用者に直に渡すのはアップロードだけ（2026-12-22 の決定）       | 必須 |
| 11-FR-55 | 保存はサーバー側暗号化。~~`x-sensitive` の項目のファイルのエンベロープ暗号化~~は廃止（2026-12-24）。封じて保存したファイルは、今まで通り `files` 鍵で開いて配る                                                                                                                                                                                              | 必須 |
| 11-FR-56 | どの提出にも結び付かないファイルは24時間で消す                                                                                                                                                                                                                                                                                                               | 必須 |

### 4-7. 要配慮個人情報（廃止）

要配慮の項目の機能は 2026-12-24 に廃止した。`x-sensitive` は無視し、ふつうの項目として扱う。DB の列（`submission.draft_sensitive`・`revision.sensitive`・`file_object.encrypted`）は残し、次のリリースで消す。

| ID       | 要件                                                                                                     | 強さ |
| -------- | -------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-60 | ~~`x-sensitive` の項目は改訂の本文とは別の列に、`sensitive` 鍵で暗号化して保存する~~（廃止。2026-12-24） | 必須 |
| 11-FR-61 | ~~閲覧・出力は `sensitive:read` の認可 + ステップアップ + 理由の記録（SPEC-09）~~（廃止。2026-12-24）    | 必須 |
| 11-FR-62 | ~~一覧・検索・通知・ログには出さない~~（廃止。2026-12-24）                                               | 必須 |

### 4-8. 回答と集計（書類とアンケートの統合）

書類とアンケートは別の機能にせず、1つのフォームとして **同じ流れ**（公開 → 受信箱の「やること」→ 下書き → 提出 → 必要なら審査 → 督促・状況の見える化）で扱う（2026-12-24 の決定）。種類は持たず、違いは次の設定（必須・審査の段・回答の単位など）だけで表す。

| ID       | 要件                                                                                                                                                                                                                                             | 強さ |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---- |
| 11-FR-70 | 要件に種類（書類・アンケート）を持たせない。どのフォームでも、審査・回答の単位・集計・出力を同じに使える                                                                                                                                         | 必須 |
| 11-FR-71 | 審査の段は0段以上。0段なら提出した時点で「回答済」（承認済と同じ扱い）になる。段があれば差し戻し・承認ができる                                                                                                                                   | 必須 |
| 11-FR-72 | 回答の単位 `respondent_scope`: `participation`（参加ごとに1つ。既定）か `member`（構成員ごとに1つ。対象の役割を指定できる。例: 出演者全員）。対象は団体を単位にも選べる（10-FR-75）。`member` のときは、提出を参加 × 要件 × 人ごとに作る         | 必須 |
| 11-FR-73 | 審査の段が0段なら、締切までは回答を直せる（新しい改訂を作り、審査なしで受け付ける）。段があるものは、承認後は 11-FR-25 でのみ直す。締切後は要件の設定（`late_policy`）に従う                                                                     | 必須 |
| 11-FR-74 | 項目の部品: 1つ選ぶ・複数選ぶ（「その他」の自由記述つき）・5段階評価・短い文・長い文・数値・日付・はい/いいえ・表・ファイル。JSON Schema と UI Schema の組で表す（11-FR-02）。項目ごとに説明・必須・台帳からの自動入力・審査者が記入を設定できる | 必須 |
| 11-FR-75 | フォームの作成・公開・集計の画面は管理者だけが使う。スタッフのワークスペースには出さない                                                                                                                                                         | 必須 |
| 11-FR-76 | 集計: 選択・段階評価は件数と割合（グラフ）、数値は合計・平均、自由記述は一覧。参加の種類・部門・回答の有無で絞り込める。CSV・XLSX で出力する（管理者だけ。13-FR-29）（SPEC-13 の出力の仕組みを使う）                                             | 必須 |
| 11-FR-77 | 回答者の表示: 出力（CSV・XLSX）に回答者（団体名・氏名）を必ず出す。伏せる設定は持たない。**匿名ではない** ことを回答画面に書く（DB の `show_respondent` は使わない）                                                                             | 必須 |
| 11-FR-78 | 「必須」のフォームだけ、未回答を督促と出展可の確認（10-FR-31）に入れる                                                                                                                                                                           | 必須 |
| 11-FR-79 | （廃止）結果の公開。集計は管理者と所管部門のスタッフだけが見る（DB の `results_public` は使わない）                                                                                                                                              | —    |

### 4-9. 複数ページの回答・提出前の確認・公開後の編集

| ID       | 要件                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | 区分 |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---- |
| 11-FR-80 | セクション: UI Schema の `ui:sections`（`id`・`title`・`description`・`keys`）で項目を分け、回答の画面は1セクションずつ、進捗バーつきで出す。表は行の要約を並べ、押すと詳細を編集する（要約の列は `ui:summary`。既定は先頭の3列）                                                                                                                                                                                                                                                                                                               | 必須 |
| 11-FR-81 | 提出前の確認: 要件の `confirm_roles` の役割（担当教員を含む）を持つ人の全員が、確認を始めた時点の内容を確認するまで提出できない（管理者も同じ）。確認中は下書きを書けない。中止すると、確認の記録は消える。提出すると、確認の記録は提出した版に残る（11-FR-85）。役割に人がいなければ始められない。回答の単位が `participation` のときだけ使える。代理操作でも確認の記録はできない（本人の同意・宣誓のため）                                                                                                                                    | 必須 |
| 11-FR-82 | 公開後の編集: 新しい公開済みの版を作り、要件を差し替える。今ある項目・表の列の値の型は変えられず、昔の版で使った名前は再び使えない。回答の単位・対象の役割・審査の段は変えられず、対象の種類は足すことだけできる。編集できる下書きは、消えた項目・列・選択肢の値を外す（文字数などに合わない値は残す）。項目が変わると、進行中の確認は解除する。改訂は変えず、提出したときの版で表示・印刷する。審査中の提出は、編集できる状態に戻ったときに合わせる。集計は今の版の項目で出す。対象者への通知は選べる                                          | 必須 |
| 11-FR-83 | 下書きは団体で共有する: ほかの人の保存を取り込み、最後に保存した人を出す。同じ項目を同時に変えたときだけ、選ばせる                                                                                                                                                                                                                                                                                                                                                                                                                              | 必須 |
| 11-FR-84 | フォームの作成は、基本情報・受付と確認・項目の3段で行う。保存していない編集はブラウザに残し、次に開いたときに続きからか新しくかを選べる。項目の並びは、項目名だけの一覧でドラッグして変え（セクションもまたげる。タッチ・キーボードでも動かせる）、行の間に新しい項目を挿入できる                                                                                                                                                                                                                                                               | 必須 |
| 11-FR-85 | 提出前の確認の宣誓: 要件の `confirm_pledges` で、確認する役割ごとに宣誓の文（1〜10個。1文は1000字まで。同じ役割の中で重複なし）を決める。確認する人は、自分の役割の宣誓すべてに同意しないと確認できない（送るのは同意した文。足りなければ 409 `pledges-required`）。確認の記録は、名前・役割・時刻と同意した文を、提出した版に残す。公開後の編集で宣誓が変わったら、進行中の確認は解除する（11-FR-82）                                                                                                                                          | 必須 |
| 11-FR-86 | 団体への通知: フォームの公開と、審査の結果（差し戻し・承認・却下・承認の取り消し）を、その提出を出せる人（構成員ごとの回答は本人）の受信箱にお知らせとして入れる。段の途中の承認と、本人たちの操作（提出・取り下げ）は知らせない。理由は本文に入れず、回答の画面で見せる（12-FR-12）                                                                                                                                                                                                                                                            | 必須 |
| 11-FR-87 | 団体ごとの締切: 管理者は、公開中のフォームの締切を、選んだ団体（一度に500件まで）だけ延ばせる。新しい締切は、フォームの締切と今より後。受付・遅延の印（11-FR-22）・回答の直し（11-FR-73）・督促（12-FR-20）・団体の画面の締切は、延ばした締切で決まる。フォームの締切を後で変えたら、遅いほうを使い、締切をなくしたフォームには効かない。延ばす・取り消すと、その団体に「締切の変更」を知らせ、前の締切の督促を終わらせる。出したあとの遅延の印は変えない。理由（任意）は管理者だけに見える。操作履歴に残す。年度の複製（11-FR-12）では写さない | 必須 |

## 5. データモデル

```sql
CREATE TABLE form_template (id uuid PRIMARY KEY, key text NOT NULL, version int NOT NULL,
  kind text NOT NULL CHECK (kind IN ('form','file','custom')), title text NOT NULL,
  schema jsonb NOT NULL, ui_schema jsonb NOT NULL DEFAULT '{}', template_file_id uuid,
  published_at timestamptz, UNIQUE (key, version));
CREATE TABLE requirement (id uuid PRIMARY KEY, edition_id uuid NOT NULL, form_template_id uuid NOT NULL,
  respondent_scope text NOT NULL DEFAULT 'participation' CHECK (respondent_scope IN ('participation','member')),
  respondent_roles text[], show_respondent boolean NOT NULL DEFAULT true, results_public boolean NOT NULL DEFAULT false,
  title text NOT NULL, target_kinds text[] NOT NULL DEFAULT '{}', -- 空なら問わない
  required boolean NOT NULL DEFAULT true,
  opens_at timestamptz, due_at timestamptz NOT NULL, late_policy text NOT NULL DEFAULT 'accept_marked',
  submitter_roles text[] NOT NULL, published_at timestamptz, copied_from uuid);
CREATE TABLE review_stage (id uuid PRIMARY KEY, requirement_id uuid NOT NULL, ord int NOT NULL,
  role jsonb NOT NULL, pass_rule text NOT NULL CHECK (pass_rule IN ('any','all')),
  sla_business_days int NOT NULL DEFAULT 3, UNIQUE (requirement_id, ord));
CREATE TABLE submission (id uuid PRIMARY KEY, participation_id uuid NOT NULL, requirement_id uuid NOT NULL,
  respondent_person_id uuid, -- respondent_scope = 'member' のときだけ
  status text NOT NULL, current_stage int, late boolean NOT NULL DEFAULT false,
  draft jsonb, draft_sensitive_enc bytea, version int NOT NULL DEFAULT 1,
  submitted_at timestamptz, decided_at timestamptz, updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (participation_id, requirement_id, respondent_person_id));
CREATE TABLE revision (id uuid PRIMARY KEY, submission_id uuid NOT NULL, number int NOT NULL,
  data jsonb NOT NULL, sensitive_enc bytea, reviewer_data jsonb NOT NULL DEFAULT '{}',
  submitted_by uuid NOT NULL, submitted_at timestamptz NOT NULL, UNIQUE (submission_id, number));
CREATE TABLE review (id uuid PRIMARY KEY, revision_id uuid NOT NULL, stage_ord int NOT NULL,
  reviewer_id uuid NOT NULL, decision text NOT NULL CHECK (decision IN ('approve','return','reject','revoke')),
  reason text, at timestamptz NOT NULL DEFAULT now());
CREATE TABLE comment (id uuid PRIMARY KEY, revision_id uuid NOT NULL, pointer text, parent_id uuid,
  author_id uuid NOT NULL, body text NOT NULL, resolved_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE reviewer_role (key text PRIMARY KEY, name text NOT NULL UNIQUE, builtin boolean NOT NULL DEFAULT false);
CREATE TABLE review_draft (id uuid PRIMARY KEY, submission_id uuid NOT NULL, revision_id uuid NOT NULL, stage_ord int NOT NULL,
  kind text NOT NULL CHECK (kind IN ('comment','reason')), pointer text NOT NULL, parent_id uuid, body text NOT NULL,
  segments jsonb NOT NULL, editors jsonb NOT NULL, version int NOT NULL, created_by uuid NOT NULL);
CREATE TABLE file_object (id uuid PRIMARY KEY, owner_person_id uuid NOT NULL, purpose text NOT NULL,
  name text NOT NULL, declared_type text, detected_type text, size bigint, sha256 bytea,
  state text NOT NULL, reject_reason text, storage_key text NOT NULL, pdf_key text, thumb_key text,
  encrypted boolean NOT NULL DEFAULT false, attached_to text, created_at timestamptz NOT NULL DEFAULT now());
```

## 6. API（抜粋）

| メソッド・パス                                                                                    | 説明                                                                       | 認可                                                         |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- | ------------------------------------------------------------ |
| `GET/POST /api/v1/form-templates`、`POST .../{id}:publish`                                        | 様式                                                                       | `admin`                                                      |
| `GET/POST /api/v1/editions/{e}/requirements`、`POST .../{id}:publish`                             | 要件                                                                       | `owner_dept`、`admin`                                        |
| `GET /api/v1/participations/{p}/submissions`                                                      | 参加の提出の一覧                                                           | `participation:read`                                         |
| `GET /api/v1/participations/{id}/submission-summaries`                                            | 参加の書類の要約（読める提出だけ。締切の早い順。`canEdit` は役割で決まる） | `participation:read`（11-FR-20・72）                         |
| `GET/PUT /api/v1/requirements/{id}/due-extensions`、`DELETE .../due-extensions/{participationId}` | 団体ごとの締切の延長（一覧・延長・取り消し）                               | `documents:admin`（11-FR-87）                                |
| `GET /api/v1/me/review-summary`、`GET /api/v1/me/reviews?edition=`                                | 自分の審査の概要（審査者か・職員か・件数）と審査待ち（段の期限の早い順）   | ログイン（自分が今の段の担当の提出だけ。11-FR-30）           |
| `GET /api/v1/submissions/{id}/review-context`                                                     | 審査の画面の材料（段・判断の履歴・審査者の書きかけ）                       | 管理者か、要件のどれかの段の担当。ほかは 404（11-FR-31・34） |
| `GET /api/v1/submissions/{id}/form`                                                               | 様式・画面の定義（値は返さない。`?revision=` で改訂の版）                  | `submission:participate`。読めなければ 404（11-FR-02・60）   |
| `GET/PUT /api/v1/submissions/{id}/draft`                                                          | 下書き（`If-Match`）                                                       | `submission:edit`                                            |
| `POST /api/v1/submissions/{id}:submit` / `:withdraw`                                              | 提出・取り下げ                                                             | `submission:submit`                                          |
| `GET /api/v1/submissions/{id}/revisions/{n}`                                                      | 改訂                                                                       | `participation:read` + 審査者                                |
| `GET /api/v1/submissions/{id}/diff?from=&to=`                                                     | 差分                                                                       | 審査の担当・管理者                                           |
| `POST /api/v1/submissions/{id}/reviews`                                                           | 判断（`decision`・`reason`・`reviewer_data`）                              | `submission:review`                                          |
| `POST /api/v1/submissions/{id}:revoke-approval`                                                   | 承認の取り消し                                                             | `admin` + 二者承認                                           |
| `GET/POST /api/v1/revisions/{id}/comments`、`POST /api/v1/comments/{id}:resolve`                  | コメント                                                                   | 提出の関係者                                                 |
| `POST /api/v1/files:presign`、`POST /api/v1/files/{id}/complete`、`GET /api/v1/files/{id}`        | ファイル                                                                   | 本人 / 添付先の閲覧権限                                      |
| `GET /api/v1/requirements/{id}/results?group_by=`                                                 | 回答の集計                                                                 | `owner_dept`、`admin`                                        |

エラー: `validation-failed`（項目ごとのエラーつき）、`deadline-passed`、`file-not-ready`、`version-conflict`。

## 7. 画面

- **団体: 提出の画面**: 左に項目、右（広い画面）にコメントのスレッド。差し戻しのコメントのある項目を強調する。自動保存の状態表示。
- **審査の画面**: 2ペイン（左に審査待ちの一覧、右に提出）。項目にコメントを付ける、審査者の欄を書く、判断のボタン。キーボードで次の提出へ移れる（`j`/`k`）。
- **フォームの作成**（管理者）: 項目・回答を求める団体・回答の単位・受付・審査の段・プレビュー・公開を1つの画面で決める。一覧は年度ごとで、前の年度から複製できる。
- **団体: フォーム**: 1つの一覧に並べ、同じ画面で回答する。審査の段が無いものはコメントの欄を出さない。
- **集計**（管理者）: どのフォームでも、グラフ・自由記述の一覧・絞り込みと出力を使える。

## 8. 受け入れ基準

- 販売届（模擬店）を入力フォーム型で作り、提出 → 模擬店部の差し戻し（項目コメント）→ 再提出（差分とコメントの強調）→ 模擬店部 → 担当教員 → 主事補の承認、の流れが E2E で通る。
- 段の担当でない人には審査ボタンが出ず、API でも拒否される（所属する団体の提出でも、段の担当なら審査できる。11-FR-32 は廃止）。
- docm、拡張子だけ PDF の実行ファイルが `rejected` になる（EICAR の試験は、ClamAV を置かないので行わない。2026-12-22）。
- 他人のファイルの署名付き URL を作ろうとすると拒否され、URL は5分で失効する。

- 展示・模擬店・出演の参加を対象にしたフォーム（単一選択・段階評価・自由記述）を GUI で作って公開すると、対象の参加の受信箱に出て、回答 → 集計（グラフ）→ CSV 出力まで通る。審査の段が0段のものは提出で「回答済」になる。
- `respondent_scope = member` のフォームで、出演者1人ずつに回答が作られ、未回答の人だけに督促が届く。

## 9. 未決事項

- 学校指定の様式（保健所の届出など）を入力フォーム型にして PDF に差し込めるか（学校の了解が要る）。
