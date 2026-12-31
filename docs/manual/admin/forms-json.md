# フォームの JSON（上級者向け）

[フォーム](forms.md)の項目は、JSON Schema（2020-12）と UI Schema で保存されています。ふつうは画面だけで作れます。画面で作れない形にしたいときだけ、「③ 項目」の「JSON（上級者向け）」を開いて直します。

紙の様式（PDF）から作るときは、[AI に渡すプロンプト](forms-json-prompt.md)を使えます。

- JSON を直すと、上の項目とプレビューにすぐ反映されます。形が正しくない間は、保存も公開もできません。
- 画面で扱えない項目は「JSON で定義」と出ます。項目名・説明・必須・並び・セクションは画面で直せ、ほかの定義はそのまま残ります。
- 条件（`if` / `then`）で出る項目は、画面では並びだけを変えられます。
- セクション（`ui:sections`）と要約の列（`ui:summary`）は、JSON と画面の両方で往復します。

## 使える拡張

| 書き方                       | 意味                                   |
| ---------------------------- | -------------------------------------- |
| `"format": "file-ref"`       | 添付のファイル                         |
| `"templateFileId": "<id>"`   | 添付の項目に付ける雛形                 |
| `"x-editableBy": "reviewer"` | 審査者が記入                           |
| `"x-prefill": "<パス>"`      | 台帳の値を、下書きを開いたときに入れる |

`x-prefill` のパスは次の6つです。ほかのパスは保存できません。

| パス                         | 入る値                         |
| ---------------------------- | ------------------------------ |
| `organization.name`          | 団体名                         |
| `participation.name`         | 企画名・店名                   |
| `participation.location`     | 場所                           |
| `participation.customerCode` | 顧客コード                     |
| `representative.name`        | 代表者の名前                   |
| `members.names`              | 構成員の名前（「、」で区切る） |

例: `"title": { "type": "string", "title": "店名", "x-prefill": "participation.name" }`

値が空のときは入りません。団体が消した値は、入れ直されません。

## セクション（`ui:sections`）

UI Schema の `ui:sections` に、回答の画面のページを順に書きます。1セクションが1ページになります。

```json
"ui:sections": [
  { "id": "s1", "title": "団体情報", "description": "", "keys": ["org", "place"] },
  { "id": "s2", "title": "調理方法", "description": "", "keys": ["method"] }
]
```

- `id` は一意にします。`title` は必須です（空のセクションは公開できません）。
- `keys` は、そのセクションに入る項目の名前です。並びは `ui:order` に従います。
- どのセクションにも入っていない項目は、最後のページに出ます。
- `ui:sections` を消すと、フォームは1ページになります。

## 表の要約（`ui:summary`）

表（配列）の項目に、回答の画面の一覧に出す列を書けます。列の名前を、表示の順に並べます。

```json
"suppliers": { "ui:summary": ["shop", "date1"] }
```

- 画面で作った表では、列の名前は `c0`・`c1`…です。
- 省くか空にすると、行の `id` を除く先頭3列が出ます。
- 存在しない名前は無視されます。

## 公開したあとの JSON

公開したフォームの JSON も直せます。「更新」で変えるとき、次のことに注意してください。

- 今ある項目の型（`type`・`format`・`items.type`）は変えられません（「回答の型と合わない項目の変更があります」と出ます）。型を変えるときは、項目を消して、別の名前で足します。
- 消した項目は集計から外れ、下書きの入力は消えます。提出済みの履歴には残ります。
- 昔のフォームで使った名前を、別の項目に使い回すことはできません。

## 要配慮の個人情報（`x-sensitive`）は使えません

「要配慮の個人情報」の機能は廃止しました。`"x-sensitive": true` は無視され、ふつうの項目として扱われます。フォームを保存するときに、この印は外れます。

## 印刷の版面（`ui:print`）

「画面の並び（UI Schema）」に `ui:print` を書くと、[提出の PDF](../guide/review.md#pdf-で保存) と「書類の ZIP」の PDF が、紙の様式に合わせた形になります。書かなければ、項目の一覧の PDF になります。

```json
{
  "ui:order": ["organization_name", "sellers"],
  "ui:print": {
    "title": "販売願",
    "blocks": [
      { "type": "heading", "text": "団体名" },
      {
        "type": "table",
        "widths": [20, 80],
        "rows": [[{ "text": "団体名", "header": true }, { "text": "{organization_name}" }]]
      },
      {
        "type": "grid",
        "perRow": 3,
        "columns": [{ "key": "name", "label": "氏名" }],
        "groups": [{ "label": "販売従事者", "field": "sellers", "slots": 9, "required": 3 }]
      }
    ]
  }
}
```

文の中の `{項目名}` は回答に置き換わります。`{表の項目.列}` は全部の行の値を「、」でつなぎます。

| `type`    | 出るもの                                                                                                                       |
| --------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `heading` | 見出し（`text`）と、横の小さな文（`note`）                                                                                     |
| `notes`   | 注意書き（`items`）                                                                                                            |
| `table`   | 表（`rows`・`head`・`widths`）。`each` に表の項目を書くと行ごとに繰り返し、`{列名}`・`{#}`（番号）を使える。`min` は最小の行数 |
| `grid`    | 番号つきのマス目（`groups`・`columns`・`perRow`）。`slots` は最小のマスの数、`required` は番号を丸で囲む数                     |
| `checks`  | 選択肢のチェックの表（`field`・`perRow`）                                                                                      |
| `box`     | 長い文章の枠（`items`・`minHeight`）                                                                                           |
| `pledges` | 宣誓。`items` の `field` が「はい」なら印が付く                                                                                |
| `images`  | 添付の画像（`field`。表の項目なら `file` に添付の列）。画像でないファイルは名前だけ                                            |
| `reviews` | 提出日と審査のコメントの表。`columns` の `roles` に審査の担当の名前、`approval` に許可の欄の見出し                             |

- 表のマス（`rows`・`head`）には、`header`・`align`・`span`・`small`・`choices`（選択肢をすべて並べる）・`sum`（合計する列。`{=}` に入る）を使えます。
- どの部品も `"pageBreak": true` で、前で改ページします。
- 版面に書いていない項目の回答は、最後の「その他の項目」に出ます。
- `type` や鍵の名前を間違えると、保存のときにエラーになります。
