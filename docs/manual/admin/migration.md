# 移行の記録

2026-12-24 に、すべての機能が旧サーバー（Hono）から Go に切り替わりました。2026-12-26 に、旧サーバーのコードと、旧サーバーへ戻す仕組み（`LEGACY_URL`・`LEGACY_ROUTES_GO`・`settings` の `migration.route_overrides`）を削除しました。不具合が出たときは、[イメージのタグを戻します](deploy.md#戻す)。

## Kosensai ID の分離（移行の日の手順）

::: warning この手順は本番では済んでいます
記録として残しています。本番で取り込み（`import-legacy`）を**もう一度実行しないでください**。Kosensai ID 側の変更を、古い内容で上書きします。
:::

旧 KOS（Hono）の人・ログインは、移行の日に **Kosensai ID**（`accounts`）と KOS（`system`）へ分けて移します。順番は次のとおりです。本番の前に、本番のバックアップから作ったステージングで同じ手順をリハーサルしてください（[SPEC-02](https://github.com/fumikun/hr/blob/main/docs/specs/02-migration.md) §5-2）。

1. **書き込みを止めて、KOS の DB のバックアップを取る。** Hono を止め、`pg_dump` で KOS の DB（`DATABASE_URL`）を取ります（戻すときのため）。
2. **KOS の DB をマイグレーションする。** `cd services/system && go run ./cmd/hr migrate up`。旧 `users` から `person`（KOS の人の台帳）が作られます。旧 Hono の `user_identities`（Microsoft の結び付け）はそのまま残ります。
3. **Kosensai ID の DB を作り、マイグレーションする。** 本番の DB・Deployment・Secret（`accounts-env`）は manifest リポジトリにあります（[nara-kosensai/manifest の docs/bootstrap.md](https://github.com/nara-kosensai/manifest/blob/main/docs/bootstrap.md)「Kosensai ID(accounts)の初回Secret投入」）。手で流すときは次のとおりです。
   ```sh
   cd services/accounts
   ACCOUNTS_DATABASE_URL=… go run ./cmd/accounts migrate up
   ```
4. **取り込みを行う。** まず `--dry-run` で件数を見て、問題がなければ外して実行します。
   ```sh
   go run ./cmd/accounts import-legacy --system-database-url=<KOS の DB の接続文字列> --dry-run
   go run ./cmd/accounts import-legacy --system-database-url=<同じ>
   ```
   - KOS の DB は読むだけです（読み取り専用のトランザクション）。書くのは Kosensai ID の DB だけで、1つのトランザクションにまとまるので、失敗したら何も残りません。
   - 本番の旧 KOS にはパスキーが無いので、`--legacy-webauthn-rp-id` は付けません（開発・検証の DB から移すときだけ使います）。
   - 最後に出る件数（`conflict`・`skipped`）を控えてください。0 でないものは、原因（同じメールの別の人など）を確かめてから先へ進みます。
5. **Kosensai ID の管理者を作る。** `go run ./cmd/accounts admin grant <メール>`。KOS の管理者は、Kosensai ID の管理者に自動では移りません（[認証とアカウント](auth.md#管理者は2種類)）。
6. **RP と service のクライアントを登録する。** `accounts oidc client add`（`hr-system` と `hr-service`）。手順は `services/accounts/README.md` の「初回の準備」にあります。
7. **KOS の設定を入れて起動する。** Kosensai ID へつなぐ設定（[認証とアカウント](auth.md)）。
8. **ドメインを切り替える。** `accounts.nara-kosensai.com` を Kosensai ID へ、`system.nara-kosensai.com` を KOS へ向けます（Ingress）。`hr.nara-kosensai.com` からの転送は、SPEC-02 の 02-FR-07 に従って別に行います。
9. **確かめる。** KOS のログイン（パスキー・Microsoft・Google・GitHub）、KOS からのログアウト。

注意:

- **取り込み（4）は、移行の日に1回だけ行います。** 終わったあとで再実行すると、KOS の写しの内容で Kosensai ID 側の変更（状態・名前など）を上書きします。
- 移すのは、人（メール・表示名・状態・有効化の日時）、Microsoft の結び付け（`tid`・`oid`）、条件を満たすパスキーです。**KOS の `is_admin` は移しません**（5）。認証アプリ（TOTP）は、旧 KOS には無いため移しません。
- 移せなかったものは、件数の `skipped` に理由つきで出ます（例: `rp_id_mismatch`、`bad_public_key`、`person_not_imported`）。
