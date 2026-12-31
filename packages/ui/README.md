# @kosensai/ui

奈良高専祭運営システム（KOS・Kosensai ID など）の共通 UI コンポーネントです。
Tailwind CSS v4 と [Base UI](https://base-ui.com)（アクセシブルなヘッドレス部品）をベースに、shadcn/ui の作り方を使って組んでいます。
トークン（色・文字・面）の考え方は [pixiv/charcoal](https://github.com/pixiv/charcoal)（Apache License 2.0）を参考にしています。

> **規約: システムの画面の UI 部品は必ず `@kosensai/ui` から使う。**
> `button` や `dialog` などを画面のコードの中に直接書かない（ネイティブの要素を、見た目のための class だけで組まない）。
> 足りない部品は、この パッケージに足してから使う。

## パッケージの構成

```
packages/ui/
├── .storybook/          Storybook の設定（main.ts / preview.tsx。テーマの切り替えはツールバーの「テーマ」）
├── src/
│   ├── styles.css       デザイントークン（:root / .dark）、Tailwind の @theme、基本の文字の設定
│   ├── index.ts         入口（全部の部品をここから export）
│   ├── lib/
│   │   ├── cn.ts        class 名の結合（clsx + tailwind-merge）、フォーカス・無効の共通 class
│   │   └── asChild.ts   asChild（shadcn 互換）を Base UI の render に変換
│   ├── components/      部品（1 ファイル 1 部品。*.stories.tsx と *.test.tsx を隣に置く）
│   ├── test/            テストの型（jest-dom）
│   └── foundations.stories.tsx   トークンの一覧（色・文字の大きさ・角・フォーカス）
└── package.json         exports: "." / "./styles.css" / "./components/*" / "./lib/*"（ソースをそのまま使う）
```

パッケージはビルドしない（ソースのまま、Vite が読む）。`exports` の `.` は `src/index.ts`。

### 依存（主なもの）

| パッケージ                                                                        | バージョン（範囲）                                      | 役割                                                 |
| --------------------------------------------------------------------------------- | ------------------------------------------------------- | ---------------------------------------------------- |
| `@base-ui/react`                                                                  | ^1.10.0                                                 | ヘッドレスの部品（Dialog・Select・Menu・Field など） |
| `tailwindcss` / `@tailwindcss/vite`                                               | ^4.3.3 / ^4.3.5                                         | 見た目（CSS-first の `@theme`）                      |
| `tw-animate-css`                                                                  | ^1.4.0                                                  | 開閉のアニメーションの補助                           |
| `class-variance-authority`                                                        | ^0.7.1                                                  | バリアント（variant / size）                         |
| `clsx` / `tailwind-merge`                                                         | ^2.1.1 / ^3.7.0                                         | `cn()`                                               |
| `lucide-react`                                                                    | ^1.55.0                                                 | アイコン                                             |
| `react` / `react-dom`                                                             | peer ^19                                                |                                                      |
| `storybook` / `@storybook/react-vite` / addon-docs / addon-a11y                   | ^11.0.7                                                 | ストーリーブック（開発用）                           |
| `vitest`（ルート） / `@testing-library/react` / `user-event` / `dom` / `jest-dom` | ルートの vitest ＋ ^16.3.3 / ^14.6.8 / ^10.4.2 / ^7.0.1 | テスト（jsdom）                                      |

## 使い方

### 1. アプリの CSS の先頭でトークンを読む

```css
/* web/src/styles.css など（@import 'tailwindcss' は書かない。このファイルが読み込む） */
@import '@kosensai/ui/styles.css';
```

`styles.css` には、Tailwind・`tw-animate-css`、トークン、`@source`（このパッケージの class を拾う設定）が入っています。

### 2. 部品を import する

```tsx
import { Button, Card, CardHeader, CardTitle, CardContent } from '@kosensai/ui';
// 個別の import（同じ部品）
import { Button } from '@kosensai/ui/components/button';
```

### 3. 通知の領域を 1 つだけ置く

```tsx
import { Toaster, toast } from '@kosensai/ui';

// アプリのルートに 1 つ
<Toaster />;

// どこからでも
toast.success('登録しました', { description: '担当が追加されました' });
toast('枠を変更しました', { action: { label: '元に戻す', onClick: undo } });
```

### 4. 画面の移動はリンク、操作はボタン

```tsx
<Button render={<a href="/schedule" />}>日程を見る</Button>;
{
  /* 既存の書き方（asChild）も動く */
}
<Button asChild variant="outline">
  <a href="/schedule">日程を見る</a>
</Button>;
```

### 5. フォーム（見出し・説明・エラーが入力欄と aria で結ばれる）

```tsx
<Field>
  <FieldLabel>メールアドレス</FieldLabel>
  <Input type="email" />
  <FieldDescription>大学のアドレスを入力してください</FieldDescription>
  {error && <FieldError>{error}</FieldError>}
</Field>
```

エラーは「置いたら表示する」。出すかどうかは呼び出し側で決める（`{error && …}`）。Base UI の検証に任せるときは `match="valueMissing"` のように指定する。

## デザイントークン

すべて `src/styles.css` にあります。色は `:root`（明るい）と `.dark`（暗い）で切り替わります（`<html class="dark">`）。印刷では常に `:root`（ライト）を使います。
名前は shadcn の既存の変数（`background` / `primary` / `muted` …）を残し、charcoal の考え方の名前（`text-1`〜`text-4`、`surface`、`assertive`、`success`）を足しています。

### 色

| トークン（Tailwind）                                      | 明るい                            | 暗い                              | 用途                                            |
| --------------------------------------------------------- | --------------------------------- | --------------------------------- | ----------------------------------------------- |
| `background` / `foreground`                               | `#ffffff` / `#171717`             | `#0a0a0a` / `#fafafa`             | 面と本文                                        |
| `primary` / `primary-foreground`                          | `#171717` / `#fafafa`             | `#fafafa` / `#171717`             | 主要ボタン（現在の見た目の無彩色を維持）        |
| `secondary` / `muted` / `accent`                          | `#f5f5f5`                         | `#262626`                         | 副次・淡い面・ホバー                            |
| `muted-foreground`（`text-text-3`）                       | `#666666`                         | `#a3a3a3`                         | 補足・プレースホルダー                          |
| `text-1` / `text-2`                                       | `#171717` / `#404040`             | `#fafafa` / `#d4d4d4`             | 本文・補足の強め                                |
| `text-4`                                                  | `#8f8f8f`                         | `#6b6b6b`                         | 無効の表示のみ（WCAG の対象外）                 |
| `text-link` / `brand`                                     | `#4338ca` / `#4f46e5`             | `#a5b4fc` / `#818cf8`             | リンク・ブランド（学校の祭りの色）              |
| `ring`                                                    | `#4f46e5`                         | `#818cf8`                         | フォーカスの輪郭（3:1 以上）                    |
| `input`（枠線）                                           | `#767676`                         | `#737373`                         | 入力欄の枠（コントロールの輪郭として 3:1 以上） |
| `destructive` / `text-assertive`                          | `#b42318`                         | `#b42318` / `#f87171`             | 削除・エラー                                    |
| `success` / `text-success`                                | `#15803d`                         | `#4ade80`                         | 成功                                            |
| `warning` / `text-warning`                                | `#b45309`                         | `#fbbf24`                         | 注意                                            |
| `*-soft`（`brand` / `success` / `warning` / `assertive`） | `#eef2ff` など                    | `#1e1b4b` など                    | 知らせ（Alert・Badge）の面                      |
| `surface-1` / `surface-2` / `surface-3`                   | `#ffffff` / `#fafafa` / `#f5f5f5` | `#171717` / `#0a0a0a` / `#262626` | 面の段階                                        |

#### コントラスト（WCAG 2.2 AA の確認結果）

上の値は、WCAG の計算式（相対輝度）で確かめています。Pass は AA の基準（本文 4.5:1、部品の輪郭・フォーカス 3:1）以上です。

| 組み合わせ                                      | 比      | 基準   | 結果                 |
| ----------------------------------------------- | ------- | ------ | -------------------- |
| 本文 `#171717` / 背景 `#ffffff`                 | 17.93:1 | 4.5    | Pass                 |
| 補足 `#666666` / 背景 `#ffffff`                 | 5.74:1  | 4.5    | Pass                 |
| 補足 `#666666` / 淡い面 `#f5f5f5`               | 5.27:1  | 4.5    | Pass                 |
| 文字 `#fafafa` / 主要ボタン `#171717`           | 17.18:1 | 4.5    | Pass                 |
| 文字 `#ffffff` / 削除ボタン `#b42318`           | 6.57:1  | 4.5    | Pass                 |
| 文字 `#ffffff` / ブランド `#4f46e5`             | 6.29:1  | 4.5    | Pass                 |
| リンク `#4338ca` / 背景 `#ffffff`               | 7.90:1  | 4.5    | Pass                 |
| エラー文字 `#b42318` / 背景 `#ffffff`           | 6.57:1  | 4.5    | Pass                 |
| エラー文字 `#b42318` / 知らせの面 `#fef2f2`     | 6.01:1  | 4.5    | Pass                 |
| 成功文字 `#15803d` / 背景 `#ffffff`             | 5.02:1  | 4.5    | Pass                 |
| 成功文字 `#15803d` / 知らせの面 `#f0fdf4`       | 4.79:1  | 4.5    | Pass                 |
| 注意文字 `#b45309` / 背景 `#ffffff`             | 5.02:1  | 4.5    | Pass                 |
| 注意文字 `#92400e` / 知らせの面 `#fffbeb`       | 6.84:1  | 4.5    | Pass                 |
| 枠線 `#767676` / 背景 `#ffffff`（入力欄）       | 4.54:1  | 3      | Pass                 |
| フォーカス `#4f46e5` / 背景 `#ffffff`           | 6.29:1  | 3      | Pass                 |
| 暗い: 補足 `#a3a3a3` / 背景 `#0a0a0a`           | 7.85:1  | 4.5    | Pass                 |
| 暗い: リンク `#a5b4fc` / 背景 `#0a0a0a`         | 9.93:1  | 4.5    | Pass                 |
| 暗い: エラー `#f87171` / 背景 `#0a0a0a`         | 7.16:1  | 4.5    | Pass                 |
| 暗い: 枠線 `#737373` / 背景 `#0a0a0a`（入力欄） | 4.18:1  | 3      | Pass                 |
| 暗い: フォーカス `#818cf8` / 背景 `#0a0a0a`     | 6.64:1  | 3      | Pass                 |
| 参考: `text-4` `#8f8f8f` / 白（無効の表示のみ） | 3.23:1  | 対象外 | 無効の表示だけに使う |

charcoal の既定の値（例: 補足 `#858585` は白で 3.5:1）は、本文の補足には届かないため、同じ考え方で値を暗くしています。

### 文字

- 字の大きさは Tailwind の名前のまま（`text-xs` … `text-3xl`）。行の高さは charcoal の段階（12/20, 14/24, 16/28, 18/28, 20/32, 24/36, 32/40）で、日本語の本文は行間を広めにしている（本文は 1.75 前後）。
- 字の並びは、OS の日本語フォントを使う（`--font-sans`: Hiragino / 游ゴシック / Meiryo / Noto Sans JP …）。Web フォントは読み込まない。
- 見出しは `text-balance`、本文は `text-pretty`。日本語は `word-break: auto-phrase`。
- `text-trim`（half-leading の調整、charcoal の考え方）: ラテン文字の見出しで使う。日本語だけの行には使わない。

### 間隔・角・影・動き

- 間隔は Tailwind の既定（4px 単位）を使う（charcoal の 4/8/16/24/40/64 と同じ）。
- 角: `rounded-sm/md/lg/xl`（`--radius` 0.625rem 基準）、`rounded-oval`（丸いバッジ用）。
- 影は小さいものだけ（`shadow-xs` / `shadow-sm` / `shadow-md` / `shadow-lg`）。charcoal は影をほぼ使わず面の段階で分けるので、ダイアログ以外は影を薄くしている。
- 無効: `disabled:opacity-50`（charcoal は 0.32。文字が読めなくなるため、既存の画面の 0.5 を維持）。
- 動き: 既定 200ms（`--duration-default`）。開閉は `data-starting-style` / `data-ending-style`。
- フォーカス: キーボードでの操作のときだけ、2px の輪郭（`ring` 色）。マウスでは出さない。
- タッチの目安: 既定の高さは、スマホで 44px（`h-11`）、PC で 36px（`sm:h-9`）。入力欄の文字はスマホで 16px（入力時の拡大を防ぐ）。

## 部品の一覧

| 分類             | 部品                                                                                                                                                                                                                                                                                                                                         |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 操作             | `Button`（variant: default / brand / secondary / outline / ghost / destructive / link、size: default / xs / sm / lg / icon / icon-xs / icon-sm / icon-lg）、`IconButton`（aria-label 必須）、`Link`                                                                                                                                          |
| 表示             | `Badge`、`Tag`（取り除ける印）、`Card`（+ Header / Title / Description / Action / Content / Footer）、`Alert`（+ Title / Description）、`Table`（+ Header / Body / Footer / Row / Head / Cell / Caption。`stack` でスマホの行カード）、`Avatar`（+ Image / Fallback）、`EmptyState`、`Separator`                                             |
| 入力             | `Field`（+ Label / Description / Error / FieldSet / FieldLegend）、`Input`、`Textarea`、`Label`、`Checkbox`（+ CheckboxGroup）、`Radio`（+ RadioGroup）、`Switch`、`Select`（+ Trigger / Value / Content / Item / Label / Group / Separator）                                                                                                |
| 重ねる           | `Dialog`（+ Trigger / Content / Header / Title / Description / Footer / Close）、`AlertDialog`（確認。背景を押しても閉じない）、`Sheet`（画面の端から。side: right / left / top / bottom）、`Popover`、`Tooltip`（+ TooltipProvider、`delayDuration`）、`DropdownMenu`（+ Item / CheckboxItem / RadioGroup / RadioItem / Label / Separator） |
| 移動             | `Tabs`（+ TabsList / TabsTrigger / TabsContent）、`Pagination`（前へ・次へ）                                                                                                                                                                                                                                                                 |
| 知らせ・読み込み | `Toaster` と `toast()`（+ `toast.success` / `error` / `warning` / `info` / `loading` / `dismiss`）、`Spinner`、`Skeleton`                                                                                                                                                                                                                    |
| 補助             | `VisuallyHidden`、`cn`                                                                                                                                                                                                                                                                                                                       |

全部、`src/index.ts` から export しています。

## 新しい部品を足す手順

1. 近い部品があれば、それを拡張する。無ければ、shadcn/ui の対応する部品（Base UI 版。`https://ui.shadcn.com/docs/components/base/<name>`）をもとにする（MIT）。
2. Base UI の部品（`@base-ui/react/<name>`）を使い、`src/components/<name>.tsx` を作る。見た目は Tailwind で直接書き、トークン（`bg-primary`、`text-text-3` など）だけを使う（生の色は書かない）。
3. 必要な操作（キーボード・フォーカス・無効・エラー）は Base UI に任せ、`focusVisibleRing` / `disabledStyle`（`lib/cn.ts`）を使う。
4. `src/index.ts` に export を足す。
5. `<name>.stories.tsx` を作る（バリアント・状態・Japanese の文字例。ダークの切り替えは自動）。
6. 振る舞いの確認が必要なら `<name>.test.tsx`（`// @vitest-environment jsdom` を先頭に）。
7. `pnpm storybook` で見て、`pnpm test` `pnpm lint` `pnpm typecheck` を通す。

## Storybook

```sh
pnpm storybook               # 開発（http://localhost:6006）
pnpm build-storybook         # 出力: packages/ui/storybook-static（コミットしない）
pnpm --filter @kosensai/ui build-storybook   # 同じ（パッケージから）
pnpm deploy-storybook        # ビルドして Cloudflare Workers（hr-storybook）に公開
```

- ツールバーの「テーマ」で明るい／暗い を切り替える（全体の `.dark`）。
- 各ストーリーの「Accessibility」タブで、a11y のアドオン（axe）の結果を見られる。
- ドキュメント（autodocs）は各部品のページにある。
- 公開の設定は `wrangler.jsonc`。`wrangler` は、Docker のビルドに `workerd` を入れないよう `packages/storybook-deploy` に置く（Dockerfile でコピーしない）。

## テスト

```sh
pnpm test                     # ルートの vitest（packages/ui/src/**/*.test.tsx を含む）
pnpm exec vitest run packages/ui/src/stories.test.tsx  # Storybook の全ストーリーをマウントして描画エラーを検出
```

`stories.test.tsx` は各 Storybook ストーリーを実際にマウントし、React の捕捉・回復エラーと `console.error` を検出します。新しいストーリーも自動で対象になるため、`pnpm test` でレンダリング時のエラーを継続的に確認できます。

振る舞いのテスト: Button（asChild / render / 無効）、Field（aria-describedby・エラー・match）、Dialog（開く・Esc・フォーカスの戻り）、Select（キーボード・マウス）、Checkbox（ラベルを押す・無効）、toast（表示・操作つき）。

## 移行（Phase 2 の対応表）

現在の `web/src/components/ui/*`（shadcn・Radix）から、`@kosensai/ui` への対応です。Phase 2 では、多くは import の差し替えだけで済むように作っています。

| 現在（web/src/components/ui） | 新しい（@kosensai/ui）                                                                                                                                                                                                                            | API の違い・注意                                                                                                                                                                                                |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `alert.tsx`                   | `Alert`、`AlertTitle`、`AlertDescription`                                                                                                                                                                                                         | variant は default / destructive / info / warning に加えて success。`info` / `warning` の色はトークン（brand-soft / warning-soft）へ。role は既定で `alert`（従来どおり）                                       |
| `badge.tsx`                   | `Badge`                                                                                                                                                                                                                                           | `asChild` は残し、`render` も使える。variant に brand / success / warning を追加。Radix の Slot は使わない                                                                                                      |
| `button.tsx`                  | `Button`、`IconButton`（新）、`Link`（新）                                                                                                                                                                                                        | variant / size の名前は同じ。`asChild` は残す。`render` も可。既定の高さはスマホで 44px。フォーカスは outline（ring 色）。`icon` 系は `aria-label` を付ける（`IconButton` は必須にしている）                    |
| `card.tsx`                    | `Card`、`CardHeader`、`CardTitle`、`CardDescription`、`CardContent`、`CardFooter`、`CardAction`（新）                                                                                                                                             | `CardTitle` は `render={<h2 />}` で見出しにできる（現在は div）                                                                                                                                                 |
| `checkbox.tsx`                | `Checkbox`、`CheckboxGroup`（新）                                                                                                                                                                                                                 | Base UI 版。`onCheckedChange` は `(checked, details)`。`indeterminate` を prop で指定。`data-state` は `data-checked` などに変わる                                                                              |
| `dialog.tsx`                  | `Dialog`、`DialogContent`、`DialogHeader`、`DialogTitle`、`DialogDescription`、`DialogFooter`、`DialogTrigger`、`DialogClose`                                                                                                                     | `DialogTrigger` / `DialogClose` は `render` で差し替え（`asChild` は使えない。Trigger の `asChild` は未対応）。`DialogDescription asChild`（ConfirmDialog.tsx）は、互換の shim で動く。`showCloseButton` は残す |
| `input.tsx`                   | `Input`                                                                                                                                                                                                                                           | Field の中に置くと、見出し・説明・エラーと自動で結ばれる。スマホで 16px                                                                                                                                         |
| `label.tsx`                   | `Label`（+ Field の `FieldLabel`）                                                                                                                                                                                                                | 入力欄と組むときは `htmlFor` を使う（従来どおり）。Field の中では `FieldLabel`                                                                                                                                  |
| `select.tsx`                  | `Select`、`SelectTrigger`、`SelectValue`、`SelectContent`、`SelectItem`、`SelectGroup`、`SelectLabel`、`SelectSeparator`                                                                                                                          | `onValueChange` は Base UI の型（`value` は `string \| null`）。`items` は子の SelectItem から自動で作る。`SelectTrigger size="sm"` は残す                                                                      |
| `sheet.tsx`                   | `Sheet`、`SheetContent`（`side`）、`SheetHeader`、`SheetTitle`、`SheetDescription`、`SheetFooter`、`SheetTrigger`、`SheetClose`                                                                                                                   | `side` は right / left / top / bottom。`showCloseButton` は残す                                                                                                                                                 |
| `sonner.tsx`                  | `Toaster`、`toast`（+ `toast.success` など）                                                                                                                                                                                                      | sonner ではなく Base UI の Toast。`toast(msg, { description, duration, action })` は同じ。`position` / `richColors` / `toast.promise` は未対応（位置は画面の下、右下）                                          |
| `table.tsx`                   | `Table`、`TableHeader`、`TableBody`、`TableFooter`、`TableRow`、`TableHead`、`TableCell`、`TableCaption`                                                                                                                                          | `stack` は残し、`data-label` / `data-primary` / `data-actions` も従来どおり。`TableHead` は `scope="col"` を既定に                                                                                              |
| `tabs.tsx`                    | `Tabs`、`TabsList`、`TabsTrigger`、`TabsContent`                                                                                                                                                                                                  | 名前は同じ。選択中の印は `data-selected`（従来の `data-state=active` ではない）。`TabsList` の見た目は同じ                                                                                                      |
| `textarea.tsx`                | `Textarea`                                                                                                                                                                                                                                        | Field の中に置くと、見出しなどと自動で結ばれる                                                                                                                                                                  |
| `tooltip.tsx`                 | `TooltipProvider`、`Tooltip`、`TooltipTrigger`、`TooltipContent`                                                                                                                                                                                  | `delayDuration` は残した（Base UI の `delay` に変換）。`TooltipTrigger` は `render={<IconButton … />}`。`TooltipContent` の既定の `sideOffset` は 6（従来は 0）。色は反転（`bg-primary`）                       |
| （なし）                      | `Field`、`FieldDescription`、`FieldError`、`FieldSet`、`FieldLegend`、`Radio`、`RadioGroup`、`Switch`、`AlertDialog` 系、`Popover`、`DropdownMenu` 系、`Spinner`、`Skeleton`、`Separator`、`Pagination`、`Avatar`、`EmptyState`、`VisuallyHidden` | 新規。画面で既に作っている部品（ConfirmDialog など）は、`AlertDialog` へ寄せられる                                                                                                                              |

Phase 2 の注意点:

- `ConfirmDialog.tsx`、`ActionBar.tsx`、`Page.tsx` などの、画面の中で作った部品は、`@kosensai/ui` の部品で組み直す（規約）。
- `web/src/styles.css` の shadcn の変数（`--primary` など）は、このパッケージの `styles.css` に移す。`@import 'tailwindcss'` は、パッケージ側に任せる（二重に読み込まない）。`stack-table` の CSS は移してある。`org-tree` の CSS は画面固有なので、web に残す。
- `radix-ui` と `sonner` は、移行後に他で使わなければ依存から外せる（今は `sonner` を `toast()` の呼び出しだけで使っている）。

## 帰属

- **pixiv/charcoal**（Apache License 2.0、© pixiv Inc.）: デザイントークンの命名（text / surface / assertive / success / outline の考え方）、文字の大きさの段階（12/14/16/20/32）と行の高さ、half-leading の調整、無効・ホバー・押したときの表現の考え方を参考にしました。値は、本文のコントラスト基準（WCAG AA）に合わせて調整しています。charcoal のソースは取り込んでいません。
- **shadcn/ui**（MIT）: 部品の構成（Card / Dialog などの分け方と API の名前）と、Base UI 版の出発点を参考にしました。
- **Base UI**（MIT, MUI）: ヘッドレスの部品（アクセシビリティ・キーボード・フォーカス）。
- **lucide**（ISC）: アイコン。
