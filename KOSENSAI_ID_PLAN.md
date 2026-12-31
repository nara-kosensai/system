# Kosensai ID の分離とモノレポ化の計画

- 決定: 2026-12-20（PLATFORM_PLAN.md §14 の 14）
- 状態: 計画。時期は未定

## 1. 目的と最終の形

ID 連携の機能を **ログインごと** HR から分け、「Kosensai ID」として独立させる。最終的にホストも分ける。

|                | Kosensai ID                                                                                                                                                                                   | HR（システム）                                                                                                          |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| ホスト         | `accounts.nara-kosensai.com`                                                                                                                                                                  | `system.nara-kosensai.com`                                                                                              |
| 持つもの       | アカウント（人の台帳）、ログイン（パスキー・TOTP・外部アカウント・メールのワンタイムコード）、セッション、OIDC Provider、SAML IdP（Buddycom）、FedCM、同意・連携しているアプリ、ID の操作履歴 | 年度・部門・団体・参加・所属、書類・審査・出力、通知と受信箱、レジ、シフト・地図・投票など旧 Hono の機能、HR の操作履歴 |
| 立場           | IdP（OP）                                                                                                                                                                                     | Kosensai ID の RP の1つ（first_party）                                                                                  |
| 今のモジュール | `identity`・`totp`・`oidc`・`saml`（FedCM は SPEC-07 で足す）                                                                                                                                 | それ以外（`directory`・`documents`・`files`・`notify`・`pos`・`privacy`・`buddycom`・`shift` など）                     |

旧 Hono の `hr.nara-kosensai.com` は、SPEC-02 の移行の日に `system.nara-kosensai.com` へ 301 で転送する（旧い URL の転送 02-FR-07 と合わせて扱う）。

リポジトリは **モノレポ** にし、2つのサービスと共通の部品を1つのリポジトリで持つ（1つの PR で両側の API の変更とテストを通せるようにするため）。

## 2. 今すぐ決めて守ること（あとで直すと高くつくもの）

1. **パスキーの RP ID は `nara-kosensai.com`（登録可能ドメイン）にする**。`WEBAUTHN_RP_ID` を本番で必ず設定する（既定の AUTH_URL のホストのままだと `hr.nara-kosensai.com` に結び付き、`accounts.` に移ったときに全員のパスキーが使えなくなる）。
2. **IdP の識別子は最初から `accounts.nara-kosensai.com` にする**。SAML の entityID・SSO の URL、OIDC の issuer は、Buddycom のコンソールや RP に登録したあとで変えると登録をやり直すことになる。accounts のサービスの公開の origin（`ID_PUBLIC_ORIGIN`）で持つ。
3. **FedCM の `.well-known/web-identity` は `nara-kosensai.com` の直下**（SPEC-07。ホストを分けても変わらない）。
4. **境界を崩さない**: `identity`・`totp`・`oidc`・`saml` は HR の機能を import しない（archtest で強制済み）。HR の機能とのつなぎは `internal/app` に置く。ID 側の表から HR の表への外部キーを新しく作らない。
5. **ID 側の秘密は ID 側だけ**: `ENC_KEYS_SAML`・`ENC_KEYS_OIDC`・TOTP の鍵は、分けたあと Kosensai ID だけが持つ。
6. 問題の詳細の URL（`httpx.ProblemBase`、今は `https://hr.nara-kosensai.com/problems/`）は、サービスごとのホストにする。

## 3. モノレポの形（目標）

```
/
├─ go.work                      # Go のモジュールをまとめる
├─ libs/go/platform/            # 共通の基盤（tx・crypto・httpx・config・outbox・listen・pdf など）。どちらのサービスの機能にも依存しない
├─ services/accounts/           # Kosensai ID（Go）。cmd/accounts、internal/{identity,totp,oidc,saml,fedcm}、db/migrations、api/openapi.yaml
├─ services/system/             # HR（Go）。cmd/system、internal/{directory,documents,...}、db/migrations、api/openapi.yaml
├─ apps/accounts-web/            # Kosensai ID の画面（ログイン・パスキー・TOTP・同意・連携しているアプリ・SAML の ID 選択）
├─ apps/system-web/             # HR の画面（今の web/ を作り直したもの）
├─ packages/ui/                 # デザインシステム（SPEC-18）。両方の画面で使う
├─ packages/api-clients/        # 両サービスの OpenAPI から作るクライアント
├─ docs/                        # 仕様書（SPEC-xx）とマニュアル
└─ legacy/server/               # 旧 Hono。移植が終わったら消す
```

- Go は1つのリポジトリに複数のモジュールを置き、`go.work` でまとめる。共通の基盤は `libs/go/platform` の1モジュールにし、サービスどうしは import しない（サービスの間は HTTP の API とイベントだけ）。
- pnpm の workspace に `apps/*`・`packages/*`・`docs/manual` を入れる。
- CI は変更のあったパスに応じて、該当するサービスのテストだけを動かす（共通の部品が変わったら両方）。
- コンテナのイメージはサービスごとに作る（`account`・`system`）。manifest のリポジトリでは Deployment・Service・Ingress・NetworkPolicy・秘密をサービスごとに分ける。

## 4. サービスの間のつなぎ

| 何を                                  | 方向                     | 方法                                                                                                                                                                                                                                                                                                                                    |
| ------------------------------------- | ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| HR へのログイン                       | system → account         | OIDC（認可コード + PKCE、PAR、first_party。初回に同意（公式の印つき）、`sub` は人の UUID）                                                                                                                                                                                                                                              |
| HR のログアウト                       | account → system         | Back-Channel Logout（SPEC-06 06-FR-41）。HR は自分のセッションを消す                                                                                                                                                                                                                                                                    |
| 人の作成・停止・休眠・退会（匿名化）  | account → system         | イベント（署名つきの webhook かキュー。届いた順と重複に耐える）。HR は人の写し（`sub` を鍵にした表示名・メール・状態）を更新する                                                                                                                                                                                                        |
| 招待・名簿の取込で人を作る            | system → account         | Kosensai ID の管理 API（クライアント認証 + 権限のスコープ）で人を作り、`sub` を受け取る                                                                                                                                                                                                                                                 |
| 招待の受け入れ                        | HR が処理（決定）        | 招待のリンクは HR（`system.`）で開く。HR にログインするには Kosensai ID が要るので、HR は招待を保ったまま `accounts.` へ送り、人はそこで登録（またはログイン）して HR に戻る（OIDC の認可要求に招待の印を付け、戻ったあと HR が招待を受け入れて所属などを作る）。Kosensai ID は登録の画面だけを持ち、招待の中身（団体・役割）は知らない |
| Buddycom の ID の割り当てと利用の許可 | system → account（決定） | HR が「この人はこの Buddycom ID を使ってよい」という許可を Kosensai ID に同期する。Kosensai ID は手元の許可だけで SAML の応答を決める（HR が止まっても会期中の Buddycom のログインが止まらないように）。08-FR-26 の決まりは同期の元（HR）で守る                                                                                         |
| 管理者・ロール                        | 両方                     | Kosensai ID は ID の管理者だけを持つ。HR の権限（スタッフ・部門・団体の役割）は HR が持ち、ID トークンに入れない                                                                                                                                                                                                                        |
| 操作履歴                              | 各自                     | サービスごとにハッシュの鎖を持つ。分けた日に両方の鎖の先頭を記録する                                                                                                                                                                                                                                                                    |

データの持ち主（2026-12-20 に推奨のとおりと決定）:

- Kosensai ID: メール、表示名、ログインの手段、セッション、2段階認証、同意、ID の停止・休眠。
- HR: 学籍番号、所属・クラス、部門・団体・役割、健康情報などの要配慮の情報、Buddycom の割り当てと許可（同期の元）。
- 学籍番号は名簿の引き当てに HR が使うので HR に置く。Kosensai ID のクレームには出さない（06-FR-21 と同じ）。

## 5. 進め方（直接作る。2026-12-20 改訂）

Go の新しいサーバーはまだ本番に出していない（本番は旧 Hono だけ）。そのため、同じホストでの段階的な切り替えは行わず、**最初から `accounts` を別のサービス・別のデータベースとして作る**。`hr.nara-kosensai.com` からの転送などの互換も考えない（本番の切り替えは SPEC-02 の移行の日に、旧 Hono から `system.`・`accounts.` へまとめて行う）。

データベースの持ち方:

- **accounts の DB（新しく作る）**: `account`（id は人の UUID。メール・表示名・状態・ID の管理者か）、パスキー・TOTP・外部アカウント・メールのコード・セッション・OIDC・SAML・同意・ID の操作履歴・Buddycom の利用の許可（HR から同期した写し）。
- **system の DB（今の DB。旧 Hono と共有）**: 今の HR の表すべて。`person` は HR の人の台帳として残す（学籍番号・所属・旧 ID・HR の状態）。`person.id` = accounts の `account.id` = OIDC の `sub`（system は first_party なので public の sub）。旧 Hono の `users` から `person` への写しのトリガーはそのまま。

作る順番:

1. **モノレポの形に移す**: §3 の配置に移す（`go.work`、`libs/go/platform`、`services/system` に今の backend、`services/accounts` の骨組み）。動きは変えない。
2. **accounts を分ける**: `identity`（ログイン・パスキー・メールのコード・Microsoft・セッション・二者承認・TOTP の解除・アカウントの回復・休眠）・`totp`・`oidc`・`saml` を `services/accounts` に移し、accounts の DB・マイグレーション・OpenAPI・`cmd/accounts` を作る。招待は system に残す（§4）。
3. **system を accounts の RP にする**: system のログインを OIDC（認可コード + PKCE + PAR、private_key_jwt）に置き換え、system のセッションを持つ。ログアウトは Back-Channel Logout で受ける。旧 Hono への内部トークンの中継は今のまま。
4. **つなぎを作る**: accounts の管理 API（system が人を作る・招待から登録へ送る）、accounts → system のイベント（作成・停止・休眠・退会・メールと表示名の変更。署名つきの webhook、アウトボックスで再送）、system → accounts の Buddycom の許可の同期。
5. **accounts の画面**（`apps/accounts-web`）: ログイン・登録・パスキー・TOTP・同意・SAML の ID の選択・連携しているアプリ・セッションの一覧。UI の作り直し（SPEC-17・18）と一緒に作る。
6. **移行の道具**（SPEC-02）: 旧 Hono の `users` から accounts の `account` と system の `person` を作る手順を、移行の日の手順書に入れる。

### 進捗（2026-12-20）

- 手順 1〜4 と 6 は済んでいる（コミット: 1 は `b3df387`、2 は `dc8cb22`・`13923cc`・`9b23d53`、3 は `471d1b9`、4 は `1ea7ac9`、6 は この作業（未コミット。コミットはレビューのあと））。
- 手順 5（`apps/accounts-web` の画面）は、UI の作り直し（SPEC-17・18）と一緒に作るので、まだ着手していない。
- 手順 6 の取り込みは `accounts import-legacy`（`services/accounts/internal/legacyimport`）。旧 HR の DB を読むだけで、人・Microsoft の結び付け・条件つきのパスキーを移す。移行の日の順番は[移行の手順](docs/manual/admin/migration.md#kosensai-id-の分離移行の日の手順)にある。`00081` は取り込みの後に流す（00081 がパスキーなどの表を消すため）。

## 6. 未決事項

- 本番の切り替えの日（SPEC-02 の移行の日。会期の前後1か月は避ける）。
- 退会の手続きをどちらに置くか（Kosensai ID の退会と HR の匿名化の順番。HR だけを抜けて ID を残すことを許すか）。

決まったこと（2026-12-20）:

- Buddycom の許可は HR から Kosensai ID へ同期する（§4）。
- 学籍番号・所属などの属性は HR が持つ（§4）。
- 招待の受け入れは HR が処理し、ログインのために Kosensai ID へ行って登録して戻る（§4）。
- リポジトリは今の `fumikun/hr` をそのままモノレポにし、manifest のリポジトリも今のまま（同じリポジトリの中でサービスごとに分ける）。
