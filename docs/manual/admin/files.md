# 添付ファイル（R2・配信の口）の設定

フォームの添付（SPEC-11 11-FR-50〜56、SPEC-19 19-NFR-21）の中身は、**Cloudflare R2**（S3 互換の非公開バケット）に置きます。利用者は**署名付き URL**で R2 へ直接送り、読みは KOS が R2 から読んで、**別の origin（`files.nara-kosensai.com`）**から流します。ウイルス検査（ClamAV）は置きません（2026-12-22 の決定）。種類の判定（マジックバイト）・マクロ付きの拒否・EXIF の除去・別 origin での配信で守ります。

R2 を設定していない間は、中身は DB に置きます。設定しなくても KOS は起動します（本番は起動時に警告を出すだけです）。**本番はまだ R2 と `files.nara-kosensai.com` を設定していません。** 設定するときに、このページの手順を上から行います。

## 1. Cloudflare の設定

### 1-1. バケット

- R2 にバケットを作ります（例 `nara-kosensai-files`）。
- **公開しません**。バケットの「公開アクセス」「カスタムドメイン」は有効にしないでください。読みは KOS だけが行います。

### 1-2. API トークン

- R2 の「API トークン」で、**Object Read & Write** のトークンを作ります。
- 対象は **そのバケット 1 つだけ**に限定します（Specify bucket）。アカウント全体の権限は与えません。
- 作ると表示される **Access Key ID** と **Secret Access Key** を控えます（Secret は一度しか表示されません）。

### 1-3. CORS（署名付き PUT の許可）

利用者のブラウザが KOS の画面（`system.nara-kosensai.com`）から R2 へ PUT できるように、バケットの CORS を設定します。許すのは **その origin からの PUT だけ**です。

```json
[
  {
    "AllowedOrigins": ["https://system.nara-kosensai.com"],
    "AllowedMethods": ["PUT"],
    "AllowedHeaders": ["Content-Type", "Content-Length"],
    "MaxAgeSeconds": 300
  }
]
```

GET・DELETE などは許しません（読みと削除は KOS のサーバーから行います）。

### 1-4. エンドポイント

`https://<アカウント ID>.r2.cloudflarestorage.com`（ダッシュボードの R2 の画面に表示されます）。

## 2. files.nara-kosensai.com の経路

配信の口は KOS と**同じプロセス・同じイメージ**の別の待ち受け口（`FILES_ADDR`、既定 `:3004`）です。KOS の API・Cookie・画面とは別の origin で、`/f/{token}` だけを受けます。

| 項目                    | 設定                                                                                                                      |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Service                 | KOS の Service に、ポート **3004**（名前 `files`）を追加する（`targetPort` も 3004）                                      |
| Ingress（IngressRoute） | ホスト `files.nara-kosensai.com` を Service の `files`（3004）へ向ける。**`system.nara-kosensai.com` を 3004 へ向けない** |
| cloudflared（Tunnel）   | 公開ホスト名 `files.nara-kosensai.com` → 同じ Service の `files`（3004）                                                  |
| DNS                     | `files.nara-kosensai.com` を Tunnel に向ける（Cloudflare の DNS）                                                         |

Ingress の後ろでは `TRUST_PROXY=1` を設定します（接続元の IP を正しく数えるため）。マニフェストの変更は運用の担当者が行います（この手順書は要件だけを書いています）。

## 3. 環境変数

| 変数                   | 既定    | 説明                                                                                                                                                                                |
| ---------------------- | ------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `R2_ENDPOINT`          | 空      | R2 のエンドポイント（`https://<アカウント ID>.r2.cloudflarestorage.com`）。`https://` のみ・パスなし                                                                                |
| `R2_BUCKET`            | 空      | バケット名                                                                                                                                                                          |
| `R2_ACCESS_KEY_ID`     | 空      | API トークンの Access Key ID                                                                                                                                                        |
| `R2_SECRET_ACCESS_KEY` | 空      | API トークンの Secret（Secret 置き場に。リポジトリには入れない）                                                                                                                    |
| `FILES_PUBLIC_ORIGIN`  | 空      | 配信の口の公開の origin（本番 `https://files.nara-kosensai.com`。開発 `http://localhost:3004`）。空なら配信は KOS の口から行う（開発・移行前）。`AUTH_URL` と違う origin であること |
| `FILES_ADDR`           | `:3004` | 配信の口の待ち受け先。`ADDR`・`POS_ADDR` と違うこと                                                                                                                                 |
| `FILES_URL_KEY`        | 空      | 配信の URL の署名鍵（HMAC-SHA256。32 バイトの base64。`openssl rand -base64 32` で作る）。`FILES_PUBLIC_ORIGIN` があるときは**必須**。`ENC_KEYS_*` とは別の鍵                       |

ルール（起動時に検査します）:

- `R2_*` の四つは**すべて設定するか、すべて空**にします。一部だけだと起動しません。
- `FILES_PUBLIC_ORIGIN` を設定したら `FILES_URL_KEY` も設定します。本番は `https://` のみです。
- 本番で `R2_*` や `FILES_PUBLIC_ORIGIN` が空のときは、起動ログに**警告**を出します（起動は止めません。移行が終わるまでの仮置きです）。

## 4. 添付の送り方（動作）

| 場面                  | 送り方                                                                                                                                                                             |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R2 がある・通常の添付 | 利用者は `POST /api/v1/files:presign` で署名付き PUT（5分。`Content-Type` と大きさを署名に含める）を受け、R2 へ直接 PUT してから `POST /api/v1/files/{id}/complete` で検めてもらう |
| R2 がない             | 従来どおり `POST /api/v1/files`（DB に置く）                                                                                                                                       |

上限は 20 MB です。状態は `pending` → `scanning` → `clean` / `rejected` の順に変わり、`clean` になるまで本人以外には見せません（11-FR-53）。

## 5. 配信（閲覧・ダウンロード）

画面の「開く」や見本・サムネイルは、KOS の `GET /api/v1/files/{id}/raw`（・`preview`・`thumbnail`）へ行きます。`FILES_PUBLIC_ORIGIN` があれば、KOS は**有効 5 分の署名付き URL**（`files.nara-kosensai.com/f/{token}`）へ 302 で送ります。URL は、ファイル・部品（原本・見本・サムネイル）・人・表示の仕方（inline か attachment）と期限を署名で縛ります。

配信の応答は、`Content-Disposition`（PDF の見本だけ `inline`、ほかは `attachment`）、`Content-Security-Policy: default-src 'none'; sandbox; frame-ancestors <KOS の origin>`、`X-Content-Type-Options: nosniff`、`Cache-Control: private, no-store`、`Referrer-Policy: no-referrer`、`Cross-Origin-Resource-Policy: same-site` を付けます。

## 6. DB の中身を R2 へ移す（`hr files migrate-to-r2`）

既存の添付（DB に置いたもの）を R2 へ移します。何度動かしても安全です。

1. R2 の四つの変数（`R2_*`）を設定して、KOS をデプロイします（`FILES_PUBLIC_ORIGIN` はまだ空でよい）。
2. KOS のプロセスで次を動かします（ローカルなら `cd services/system && go run ./cmd/hr files migrate-to-r2`）。

   ```text
   migrated=12 skipped=0 failed=0
   ```

   - 一件ずつ R2 に書き、**読み直した中身の sha256 が DB の中身と合ったものだけ**保存先を R2 に切り替え、DB の中身を消します。
   - 以前に封じて保存した添付は、封じたまま（暗号文のまま）コピーします。鍵は使いません。
   - `failed=N` のときは、表示された ID と理由を見て直し、もう一度動かします。切り替えの済んだ行は次から対象になりません。
   - 中身のない行は `skipped` に数えます。

3. `failed=0` を確かめてから、`FILES_PUBLIC_ORIGIN` と `FILES_URL_KEY` を設定し、配信の口（§2）を開けます。

注意: 移行で R2 に移した画像には、サムネイルは作りません（添付のあとに検めたものだけ作ります）。

## 7. 保存期間と消去（SPEC-19 19-NFR-21）

- **提出に参照されないまま 24 時間たったファイル**（11-FR-56）: DB の行は消し、R2 の中身は**削除の印**を付けるだけにします（R2 には版管理がないため、取り違えを戻せるように）。
- **削除の印から 30 日たった R2 の中身**は、毎日 04:00（日本時間）に消します（原本とサムネイルの両方）。
- **個人情報の自動消去**（保存期限を過ぎた年度の提出のファイル）は、**即座に** R2 の中身を消します。行は名前・大きさ・確認値として残します（19-FR-61）。

## 8. 確かめ方と困りごと

- **アップロードが失敗する（ブラウザのコンソールに CORS のエラー）**: §1-3 の CORS の `AllowedOrigins` が `https://system.nara-kosensai.com` か、`AllowedMethods` に `PUT` があるかを確かめます。
- **`409 file-upload-incomplete`**: R2 に中身がまだありません。PUT が終わる前に complete が呼ばれています（画面は自動で直接の送信には戻りません）。
- **`410 link-expired`**: 配信の URL の 5 分が過ぎました。画面をもう一度開き直します。
- **`503 storage-unavailable`**: 行の保存先（R2）が設定されていません。R2 の四つの変数を確かめます。
- 起動ログの `R2_* is not set` や `FILES_PUBLIC_ORIGIN is not set` は、その機能が未設定のまま動いていることを示します（本番では警告のみ）。

## PDF の変換（Gotenberg）

提出の PDF・名札・店札・出展者リスト（PDF）・Word や Excel の見本は、[Gotenberg](https://github.com/gotenberg/gotenberg)（本番と開発はイメージ `gotenberg/gotenberg:9.16.0`、ポート 3000）で作ります。KOS からだけ届く場所で動かし、公開しないでください。外向きの通信も要りません。

- KOS の環境変数 `GOTENBERG_URL` に宛先を書きます（例 `http://gotenberg:3000`）。
- 空のままなら PDF は作れません。「PDFを保存」は未設定と表示され、「書類の ZIP」には PDF の代わりに JSON が入ります。
- 手元の開発: `docker compose up -d` で一緒に起動します。`pnpm dev:go` は、`GOTENBERG_URL` がなければ `http://localhost:3005` を使います。
