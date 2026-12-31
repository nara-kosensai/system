# 模擬店のレジ（POS）の設定

模擬店のレジ・キッチン・呼び出し表示・委員会の管理画面と、来場者のモバイルオーダー（`/m/`）は、**`https://pos.nara-kosensai.com`** で配ります（SPEC-21 21-FR-90）。KOS（`https://system.nara-kosensai.com`）には POS の画面を置かず、団体のページから POS へのリンクだけを出します。

- POS は `services/pos`（別のプロセス・別のイメージ `hr-pos`）が、`:3003`（`POS_ADDR`）で待ち受けます。KOS（`hr-system`）は `:3001` だけです。DB は KOS と共用します（表の移行は `services/system` が持つ）。
- POS は KOS と別の origin なので、Cookie・CSRF・CSP は POS のホストだけで閉じます（KOS の Cookie は POS に送られず、POS の Cookie は KOS に送られません）。
- POS の画面にログインするのは Kosensai ID です（RP。クライアント ID は `pos`）。ログインした人の `sub`（KOS の人の id）で、KOS の名簿と権限から担当・店長・委員会を決めます（21-FR-93）。KOS に登録されていない人（Kosensai ID だけにいる人）は入れません。
- `POS_PUBLIC_ORIGIN` は本番で必ず設定します（設定の検査で起動が止まります）。KOS（`hr-system`）も同じ値を読み、「レジを開く」のリンクに使います。

## 1. DNS と入口（Ingress）

`pos.nara-kosensai.com` を、VPS の k3s の Ingress（またはトンネル）で POS に向けます。POS は別の Deployment `hr-pos` と Service `hr-pos` で動きます（KOS の Service `hr` は POS の口を持ちません）。

Service `hr-pos` は、次のとおりです。

```yaml
ports:
  - name: http
    port: 3003
    targetPort: 3003
```

Ingress（Traefik）は、KOS と同じく cert-manager で証明書を取ります。すべてのパスを `hr-pos` の口へ送ります。

```yaml
spec:
  tls:
    - hosts: [pos.nara-kosensai.com]
      secretName: pos-nara-kosensai-com-tls
  rules:
    - host: pos.nara-kosensai.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: hr-pos
                port:
                  name: http
```

トンネル（cloudflared）を使うときは、公開のホスト名 `pos.nara-kosensai.com` を `http://hr-pos:3003` に向けます。Pod の配置とマニフェストは、デプロイ用のリポジトリ（`nara-kosensai/manifest`）で管理します。切り替えの順番は [デプロイ](deploy.md) の「模擬店のレジ（hr-pos）を切り替える」を見てください。

::: warning 前段のプロキシ
Ingress の後ろでは `TRUST_PROXY=1` を設定します（接続元の IP を正しく数えるため）。Cookie の `Secure` は `POS_PUBLIC_ORIGIN` の `https://` で付きます。
:::

## 2. POS の RP の鍵を作る

KOS の RP の鍵（[認証とアカウント](auth.md)。手順は `services/accounts/README.md` の「初回の準備」）と同じ作り方です。POS の秘密鍵は、`hr-pos` の Pod の環境変数 `POS_OIDC_KEY` にだけ入れ、Kosensai ID には公開鍵（JWK Set）だけを渡します。

```sh
openssl ecparam -name prime256v1 -genkey -noout | openssl pkcs8 -topk8 -nocrypt -out pos-rp.pem
```

公開鍵を JWK Set（`pos-rp.jwks.json`）にします。`kid` は、KOS が署名に使うものと同じ作り方（`hr-` と公開鍵の SHA-256 の先頭 6 バイトの 16 進）にします。

```sh
KID="hr-$(openssl pkey -in pos-rp.pem -pubout -outform DER | openssl dgst -sha256 -binary | head -c 6 | xxd -p)"
X=$(openssl pkey -in pos-rp.pem -pubout -outform DER | tail -c 65 | head -c 32 | basenc --base64url | tr -d '=')
Y=$(openssl pkey -in pos-rp.pem -pubout -outform DER | tail -c 32 | basenc --base64url | tr -d '=')
printf '{"keys":[{"kty":"EC","crv":"P-256","alg":"ES256","use":"sig","kid":"%s","x":"%s","y":"%s"}]}\n' "$KID" "$X" "$Y" > pos-rp.jwks.json
```

- `pos-rp.pem` は秘密です。Secret に入れたら、手元のファイルは消します。
- `pos-rp.jwks.json` の `kid` が、`pos-rp.pem` から作る値と一致しているか確かめてください（上の `KID` と同じ値）。

## 3. Kosensai ID に `pos` クライアントを登録する

Kosensai ID の運用の環境（`ACCOUNTS_DATABASE_URL` が指す DB）で、次を実行します。first-party・機密・PAR と private_key_jwt。`--first-party` を付けると、同意の画面に「公式アプリ」の印が出ます。

```sh
accounts oidc client add \
  --id pos \
  --name "POS（模擬店のレジ）" \
  --redirect https://pos.nara-kosensai.com/api/v1/auth/callback \
  --post-logout https://pos.nara-kosensai.com/ \
  --backchannel https://pos.nara-kosensai.com/backchannel-logout \
  --jwks pos-rp.jwks.json \
  --first-party \
  --scope openid --scope profile --scope email
```

- `--redirect`（繰り返せます）は、ログインのあとに戻る URL（POS の `/api/v1/auth/callback`）。
- `--post-logout` は、POS からログアウトしたあとに戻る URL（POS のトップ）。
- `--backchannel` は、Kosensai ID からログアウトが起きたとき、POS のセッションを閉じる通知の送り先です。
- 同じ `--id` が既にあるときは、`--if-missing` を付けると何もしません（再実行しても安全）。登録内容を変えるときは、管理画面（二者承認。06-FR-50）で変えます。

::: tip 開発との違い
ローカルの開発では `make dev-setup` が、`pos` の登録（戻り先は `http://localhost:3010`）と鍵を作ります。本番の上の手順は、本番の origin と鍵だけが違います。
:::

## 4. `hr-pos` の環境変数を設定する

`hr-pos`（`services/pos`）の Pod に、次を設定します（[環境変数・設定](config.md#pos模擬店のレジ)）。KOS（`hr-system`）に残すのは `POS_PUBLIC_ORIGIN` だけです（「レジを開く」のリンク）。

| 変数                        | 値（本番の例）                                    | 説明                                                                                                                                                |
| --------------------------- | ------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `POS_PUBLIC_ORIGIN`         | `https://pos.nara-kosensai.com`                   | POS の公開の origin。**本番では必須**（KOS と違う origin）                                                                                          |
| `POS_OIDC_KEY`              | `pos-rp.pem` の中身（PEM）                        | POS の RP の秘密鍵。**本番では必須**                                                                                                                |
| `POS_OIDC_CLIENT_ID`        | `pos`                                             | 上で登録したクライアント ID（既定 `pos`）                                                                                                           |
| `POS_ADDR`                  | `:3003`                                           | POS の口の待ち受け先（既定 `:3003`。Service `hr-pos` の `targetPort` と揃える）                                                                     |
| `POS_STATIC_DIR`            | `/pos/dist`                                       | POS の SPA（イメージに入っている。既定の値）                                                                                                        |
| `ACCOUNTS_ISSUER`           | `https://accounts.nara-kosensai.com`              | 既にある設定。POS のログインにも使う                                                                                                                |
| `WEBPUSH_VAPID_PRIVATE_KEY` | `hr vapid-key` で作った鍵（base64url の32バイト） | モバイルのできあがりの通知（Web Push）に使う。**なければ Push は使えず、来場者の画面に通知の鍵（`pushKey`）も出ない**（通知はなくても注文は使える） |
| `WEBPUSH_SUBJECT`           | `mailto:no-reply@nara-kosensai.com`               | VAPID の連絡先（既定）。POS と共用（KOS と同じ鍵を使う）                                                                                            |

`POS_OIDC_KEY` は改行を含む PEM なので、Secret から環境変数に入れるときは、改行を保ったまま渡してください（`kubectl create secret generic … --from-file=POS_OIDC_KEY=pos-rp.pem` などでファイルとして渡し、起動時に読ませる形でも構いません）。

### Web Push の鍵

POS と KOS は同じ `WEBPUSH_*` の設定を使います（別の鍵を作らない）。鍵は次で作ります。

```sh
hr vapid-key
```

出た `WEBPUSH_VAPID_PRIVATE_KEY` を Secret に入れ、Pod を再起動します。来場者の画面の `pushKey` は、この鍵の公開鍵です（秘密鍵は外に出ません）。鍵を変えると、既存の購読は届かなくなるので、来場者は画面を開き直して購読し直します。

## 担当と名簿（運用）

- 店舗の担当は、**所属（SPEC-10 の参加の所属）の役職で自動で決まります**。代表者は店長、販売・調理・食材の担当は担当です（21-FR-02）。名簿に手で足す必要はありません。
- 手で足した担当（名簿の「直接」）は、所属に関係なく外せます。所属で決まる人を店舗の名簿から外そうとすると `409`（所属を外すのが正です）。
- 店長が担当を足すときは、名前・ふりがな・学籍番号で探します（参加の所属の人だけが出ます）。
- **受け渡し済みの注文の取り消し**と、**店舗の受付の固定（委員会）の変更**は、再認証（パスキーか2段階認証。直近5分）が要ります。画面は再認証の画面へ送ります。戻ったら、もう一度押してください（21-FR-92）。
- 委員会は、店舗の担当へお知らせを送れます。担当の人の受信箱（SPEC-12）に入り、店舗の設定の「お知らせ」で既読になります（21-FR-74）。

## 商品とレジの使い方（運用）

- **アレルゲン**は商品の編集で登録します（特定原材料9品目と、準ずるもの20品目）。登録するまで、レジと来場者のメニューには「アレルゲン未登録（店頭で確かめてください）」と出ます。何も選ばずに登録すると「該当なし」と出るので、原材料を確かめてから登録してください。
- **並び順**は、商品の画面の「並び替える」で変えます。レジとモバイルオーダーのメニューに同じ順で出ます。
- 「メニューに出す」を切った商品は、レジにもモバイルオーダーにも出ません。
- **キーボードのレジ**: `1`〜`9`・`0` で商品を1つ足し、`Shift`＋番号で1つ減らし、`Enter` で注文します。11番目からは、分類のタブで絞ると番号が付きます。
- **キッチン**は「大きく表示」と「全画面」を選べます（大きさは端末ごとに覚えます）。
- 新しい版を配ると、レジ・キッチン・表示の画面は5分以内に気づき、注文の途中でないときに自動で読み込み直します。

## 5. 確かめる

起動後、次を確かめます。

| 確かめること                                        | 期待する結果                                                                                                              |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `https://pos.nara-kosensai.com/readyz`              | `200`                                                                                                                     |
| `https://pos.nara-kosensai.com/`（ログインなし）    | `302`。店舗側のログインの画面へ送られる（`/login?next=%2F`。FedCM を試し、使えなければ Kosensai ID のリダイレクトへ移る） |
| ログインする（KOS の人）                            | POS のトップに戻り、担当の店舗が出る。KOS にログインしていなくても使える                                                  |
| `https://system.nara-kosensai.com/api/v1/pos/shops` | `404`（POS の API は KOS の口にない）                                                                                     |
| `https://pos.nara-kosensai.com/m/<コード>`          | ログインなしで開く（来場者の画面）。WEBPUSH の鍵があれば、応答に `pushKey` が出る                                         |
| `https://pos.nara-kosensai.com/api/v1/pos/me`       | ログイン後、自分の名前・委員会か・担当の店舗が出る                                                                        |

KOS の人でない人がログインすると、`/auth/error?error=not-invited`（「高専祭の運営（KOS）に登録されていない」）の画面が出ます。

## 6. 止めるとき・戻すとき

- POS を止めるには、`hr-pos` の Deployment を `replicas: 0` にします（KOS は影響を受けません。POS は止まります）。
- Kosensai ID の `pos` クライアントを無効にすると、POS の新しいログインは止まります（既存のセッションは、期限か Back-Channel Logout で終わります）。
- 鍵を漏えいしたときは、`pos-rp.pem` を作り直して Secret を入れ替え、`pos` の公開鍵を二者承認で更新します（06-FR-54）。

## 開発環境で試す（ローカル）

`make dev-setup` のあとに `pnpm db:seed:pos`（`scripts/dev-seed-pos.sh`）を実行すると、店舗 `dev-shop`（営業中）と商品 2 つ、担当（店長）`single@example.test` が入ります。何度実行しても安全です。担当の人は `DEV_POS_MANAGER_EMAIL` で変えられます。本番では実行しません。
