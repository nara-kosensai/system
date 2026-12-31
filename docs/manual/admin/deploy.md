# デプロイ

## 流れ

1. `make ci` を流す（CI と同じ検査）
2. DB のバックアップを取る（[運用](operations.md#バックアップ)）
3. デプロイするコミットを `main` に push する
4. `scripts/deploy.sh` を実行する。イメージを作って `ghcr.io/fumikun/` に push し、別リポジトリ `nara-kosensai/manifest` の `hr/kustomization.yaml` のタグをコミットの sha に書き換えます
5. ArgoCD の Application `hr`（自動同期）が差分を検知して、VPS 上の k3s に反映する。マイグレーションは、新しい版が起動する前に自動で流れます
6. `https://system.nara-kosensai.com/readyz` が 200 になることを確かめる

`scripts/deploy.sh` は、実行した場所の `HEAD` のコミットをビルドします。コミットしていない変更は入りません。

**変更がないイメージは、ビルドせずに今のまま使います。** ビルドの前に、今デプロイされているコミット（manifest のタグ）と比べ、Dockerfile と、それが `COPY` するファイルがどれも同じなら、タグを書き換えません。そのイメージの Pod も入れ替わりません。そのため、`hr/kustomization.yaml` のタグはイメージごとに違うことがあります。GitHub Actions も同じ判定をします（`scripts/lib/images.sh`）。

ベースイメージ（`golang:1.26` など、版を固定していないもの）の更新は、この比較では分かりません。更新を取り込むときは、新しいコミットで `scripts/deploy.sh --rebuild` を使います。

| 使い方                        | 動き                                                         |
| ----------------------------- | ------------------------------------------------------------ |
| `scripts/deploy.sh`           | 確認のあと、変更のあるイメージをデプロイする                 |
| `scripts/deploy.sh --dry-run` | ビルドと manifest の差分の表示だけ。どこにも push しない     |
| `scripts/deploy.sh hr-system` | 指定したイメージだけ（`hr-system`・`hr-pos`・`hr-accounts`） |
| `scripts/deploy.sh --rebuild` | 変更がないイメージも作り直す                                 |
| `scripts/deploy.sh --staging` | 本番ではなく[ステージング](#ステージング)に反映する          |
| `scripts/deploy.sh --yes`     | 確認を省く                                                   |

GitHub Actions（`.github/workflows/deploy.yml`）も、`main` への push で検査とデプロイの 4 を行います（`MANIFEST_REPO_TOKEN` の Secret が要ります）。Actions が動かないときは、上の手順を手元で行います。

| 公開の URL                           | 内容                         |
| ------------------------------------ | ---------------------------- |
| `https://system.nara-kosensai.com`   | KOS。マニュアルは `/manual/` |
| `https://accounts.nara-kosensai.com` | Kosensai ID                  |
| `https://pos.nara-kosensai.com`      | POS                          |
| `https://hr.nara-kosensai.com`       | 旧 URL。KOS へ転送する       |

## ステージング

`https://system-staging.nara-kosensai.com`（KOS）と `https://pos-staging.nara-kosensai.com`（POS）は、本番に出す前の確認用の環境です。本番とは namespace（`hr-staging`）も DB も別で、入っているのは開発用のテストデータだけです。本番のデータは入れないでください。

1. 試したいコミットを push する（ブランチは何でもよい）
2. そのコミットを手元に出して `scripts/deploy.sh --staging` を実行する（KOS と POS のうち、変更のあるほうを反映する。片方だけなら `scripts/deploy.sh --staging hr-pos`）

- **ログイン**: 画面の左下の「開発用」か、ログイン画面の「テストアカウントでログイン」で人を選びます。パスワードは要りません。誰でも管理者になれるので、Cloudflare Access で入れる人を絞っています。Access を外さないでください。入れる人は、本番の KOS の「システム設定」→[「ステージングに入れる人」](staging-access.md)で変えられます
- **POS のログイン**: 開くと、テストアカウントを選ぶ画面が出ます。KOS とは別にログインします。店長・担当は、担当の店舗が名前の下に出ます。再認証を求める操作では同じ画面に戻るので、もう一度選んでから、操作をやり直してください
- **テストデータ**: KOS の Pod の起動のたびに、足りない分だけ作ります（`hr dev-seed`）。POS の店舗（`/m/dev-shop1`・`/m/dev-shop2`）と商品も入ります。DB は KOS と POS で共用です
- **動かないもの**: Kosensai ID のログインと連携、Microsoft のログイン（[設定する](#ステージングで-microsoft-のログインを使う)まで）、POS のできあがりの通知（Web Push）、来場者アプリの取り込み、メールの送信
- **DB を作り直す**: `kubectl -n hr-staging delete statefulset/db pvc/db-data-db-0` のあと、`kubectl -n hr-staging rollout restart deployment/hr`

### ステージングで Microsoft のログインを使う

namespace `hr-staging` の KOS（`hr`）と POS（`hr-pos`）の両方に、次の値を入れます。

| 変数                                | 値                                          | 置き場所 |
| ----------------------------------- | ------------------------------------------- | -------- |
| `AUTH_PROVIDER`                     | `entra`                                     | 環境変数 |
| `ALLOWED_TENANT_IDS`                | `72fe835d-5e95-4512-8ae0-a7b38af25fc8`      | 環境変数 |
| `ALLOWED_EMAIL_DOMAINS`             | `nara-k.ac.jp,nara.kosen-ac.jp`             | 環境変数 |
| `AUTH_MICROSOFT_ENTRA_ID_ID`        | 上のテナントのアプリの登録のクライアント ID | 環境変数 |
| `AUTH_MICROSOFT_ENTRA_ID_SECRET`    | 同じ登録のクライアントシークレット          | Secret   |
| `AUTH_MICROSOFT_ENTRA_ID_AUTHORITY` | 設定しない（あれば消す）                    | —        |

アプリの登録には、リダイレクト URI（種類は Web）として次の4つを足します。後の2つはログアウトの戻り先です。ID トークンの任意の要求に `email` と `auth_time` も足します。

- `https://system-staging.nara-kosensai.com/api/v1/auth/callback`
- `https://pos-staging.nara-kosensai.com/api/v1/auth/callback`
- `https://system-staging.nara-kosensai.com/`
- `https://pos-staging.nara-kosensai.com/`

KOS は `AUTH_DEV_LOGIN=true` のままでも、Microsoft とテストアカウントの両方が使えます。POS は `AUTH_DEV_LOGIN=true` の間、テストアカウントの画面だけになるので、POS で Microsoft を試すときは `hr-pos` から `AUTH_DEV_LOGIN` を外します。

`APP_ENV=staging` は、`AUTH_URL`（POS は `POS_PUBLIC_ORIGIN`）のホスト名の先頭が `-staging` で終わらないと起動しません。本番の URL で開発用ログインが開くのを防ぐためです。

## 戻す

`nara-kosensai/manifest` の `hr/kustomization.yaml` のタグを、前のコミットの sha に戻して push します（デプロイのコミットを `git revert` する）。DB のマイグレーションは戻りません。更新中は新旧の版が同じ DB を使うので、マイグレーションは前の版でも動く変更にしてください。

## イメージ

| イメージ      | Dockerfile                     | 中身                                                                                                                                                 |
| ------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `hr-system`   | `services/system/Dockerfile`   | KOS。distroless（非 root、読み取り専用ルート可）。Go のバイナリ、KOS の SPA、**このマニュアル**、自動割り当てのソルバー（HiGHS）。ポート 3001        |
| `hr-pos`      | `services/pos/Dockerfile`      | 模擬店のレジ（POS）。distroless（非 root、読み取り専用ルート可）。Go のバイナリ（`/pos-server`）と POS の SPA。ポート 3003。DB は `hr-system` と共用 |
| `hr-accounts` | `services/accounts/Dockerfile` | Kosensai ID                                                                                                                                          |

Pod の配置は `nara-kosensai/manifest` で管理します。自動割り当ては一時ファイルを使うので、`hr-system` には書き込める `/tmp` が要ります。PDF の変換（Gotenberg）は別の Pod です。

`hr-system` は、ビルドの引数 `VERSION`（イメージのタグと同じコミットの SHA）を画面にも入れます。利用者の「設定」の「システムのリビジョン」に出るので、問い合わせのときに、どの版を見ているかが分かります（更新を反映していない端末では、古い版のまま出ます）。

## 模擬店のレジ（hr-pos）を切り替える

POS は `hr-system` の中の口（3003）から、別のイメージ `hr-pos`（Deployment と Service の `hr-pos`）へ移しました。DB は共用で、この切り替えに新しい移行はありません。新しい `hr-system` は 3003 を開かないので、**`hr-pos` を先に動かし、入口を移してから、`hr-system` を更新します**。この順番なら POS は止まりません。

1. **`hr-pos` のイメージだけを先に作る**。コミットしてから `scripts/deploy.sh hr-pos` と同じ手順でビルドし、ghcr に push する（`hr-system` はまだ更新しない）。
2. **manifest に `hr-pos` を足す（入口はまだ向けない）**。`hr/pos-deployment.yaml`（Deployment と Service）と、`hr/kustomization.yaml` の `resources`・`images`（`newTag` は手順 1 のタグ）。値は `hr-env` の Secret から、POS が要るキーだけを渡す。
3. `hr-pos` の Pod が Ready になったら、**入口を移す**。`hr/pos-ingress-route.yaml` の `services` を `hr` から `hr-pos`（3003）に変える。`https://pos.nara-kosensai.com/readyz` が 200 で、`hr-pos` の Pod のログに要求が出ることを確かめる。
4. **`main` に push する**。CI が全部のイメージを作り、manifest のタグを書き換え、`hr-system` が POS のない版になる。`images` に `hr-pos` がないと、CI はここで失敗して止まる。
5. **後始末**。Service `hr` から 3003 を外し、Deployment `hr` の 3003 の `containerPort` を外す。

手順 3 と 4 の間は、古い `hr-system` と `hr-pos` が同じ outbox を読みます。古い版は新しいイベント `notify.pos-notice` を知らないので、この間に送った委員会のお知らせは KOS の受信箱に入らないことがあります（POS の画面には出ます）。手順 4 まで続けて行ってください。

**戻し方**: 手順 4 の前なら、入口を `hr` に戻すだけです。手順 4 の後は、`hr/kustomization.yaml` の `hr-system` のタグを前の sha に戻し、Service `hr` の 3003 を戻してから、入口を `hr` に向けます。移行がないので、DB は戻しません。

## 起動前の確認

- `make ci` が最後まで通ること（`ci: all checks passed`）
- 本番の設定は、起動時に検査されます（[環境変数・設定](config.md)）。誤りがあると**起動しません**
- 画面の動きを変えたときは、手元で動かして確かめる（[開発](development.md)）

## このマニュアルの配信

マニュアルは次の経路で配られます。

1. `services/system/Dockerfile` の `web` ステージで、SPA のビルドのあとに `docs/manual` をビルドし、`web/dist/manual/` に置く
2. 事前圧縮（`.zst`・`.gz`）を作る
3. Go が `STATIC_DIR` の中を起動時に読み込み、`/manual/` として配る（`/manual/` の下に無いパスは 404。SPA の画面には落ちません）

別のホスティングは使いません。アプリと同じ URL・同じ認証の外（ログイン不要）で、セキュリティヘッダー（CSP など）も SPA と同じものが付きます。ビルドの後処理で、ページの埋め込みスクリプトを外部ファイルに出して CSP（`script-src 'self'`）に合わせています。

マニュアルに載せるのは運用手順で、秘密の値は書きません。公開してよくない内容を足すときは、配信方法を見直してください。
