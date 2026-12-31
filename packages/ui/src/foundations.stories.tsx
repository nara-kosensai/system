import type { Meta, StoryObj } from '@storybook/react-vite';

const swatches: [string, string][] = [
  ['background', 'bg-background'],
  ['foreground', 'bg-foreground'],
  ['primary', 'bg-primary'],
  ['secondary', 'bg-secondary'],
  ['muted', 'bg-muted'],
  ['accent', 'bg-accent'],
  ['destructive', 'bg-destructive'],
  ['border', 'bg-border'],
  ['input', 'bg-input'],
  ['ring', 'bg-ring'],
  ['brand', 'bg-brand'],
  ['brand-soft', 'bg-brand-soft'],
  ['success', 'bg-success'],
  ['success-soft', 'bg-success-soft'],
  ['warning', 'bg-warning'],
  ['warning-soft', 'bg-warning-soft'],
  ['assertive-soft', 'bg-assertive-soft'],
  ['surface-1', 'bg-surface-1'],
  ['surface-2', 'bg-surface-2'],
  ['surface-3', 'bg-surface-3'],
];

const textTokens: [string, string][] = [
  ['text-1（本文）', 'text-text-1'],
  ['text-2（補足の強め）', 'text-text-2'],
  ['text-3（補足・プレースホルダー）', 'text-text-3'],
  ['text-4（無効の表示のみ。WCAG の対象外）', 'text-text-4'],
  ['text-link（リンク）', 'text-text-link'],
  ['text-assertive（エラー）', 'text-text-assertive'],
  ['text-success（成功）', 'text-text-success'],
  ['text-warning（注意）', 'text-text-warning'],
];

const sizes: [string, string][] = [
  ['text-xs 12 / 20', 'text-xs'],
  ['text-sm 14 / 24', 'text-sm'],
  ['text-base 16 / 28（本文）', 'text-base'],
  ['text-lg 18 / 28', 'text-lg'],
  ['text-xl 20 / 32', 'text-xl'],
  ['text-2xl 24 / 36', 'text-2xl'],
  ['text-3xl 32 / 40', 'text-3xl'],
];

function Tokens() {
  return (
    <div className="flex max-w-4xl flex-col gap-10">
      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">色（トークン）</h2>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {swatches.map(([name, cls]) => (
            <div key={name} className="overflow-hidden rounded-lg border bg-card text-xs">
              <div className={`h-12 ${cls} border-b`} />
              <div className="p-2 font-mono">{name}</div>
            </div>
          ))}
        </div>
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="text-xl font-semibold">文字の色</h2>
        <ul className="flex flex-col gap-2 rounded-lg border bg-card p-4">
          {textTokens.map(([name, cls]) => (
            <li key={name} className={`${cls} text-base`}>
              <span className="font-mono text-xs text-text-3">{name}</span> 奈良高専祭の運営
            </li>
          ))}
        </ul>
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="text-xl font-semibold">フォント（約物 → 欧文 → 和文）</h2>
        <div className="flex flex-col gap-2 rounded-lg border bg-card p-4">
          <p className="text-base">Kosensai Online System 奈良高専祭 Inter Aa「約物」（…）！？</p>
          <p className="font-mono text-xs text-text-3">
            --font-sans: YakuHanJP, Inter Variable, Noto Sans JP Variable, …
          </p>
        </div>
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="text-xl font-semibold">文字の大きさ（日本語の本文は 1.75 前後の行間）</h2>
        <div className="flex flex-col gap-3 rounded-lg border bg-card p-4">
          {sizes.map(([label, cls]) => (
            <p key={label} className={cls}>
              <span className="mr-3 inline-block w-56 font-mono text-xs text-text-3">{label}</span>
              模擬店の割り当てを確認します
            </p>
          ))}
        </div>
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="text-xl font-semibold">角の丸み・フォーカス</h2>
        <div className="flex flex-wrap items-center gap-4">
          <div className="size-16 rounded-sm border bg-card" />
          <div className="size-16 rounded-md border bg-card" />
          <div className="size-16 rounded-lg border bg-card" />
          <div className="size-16 rounded-xl border bg-card" />
          <button
            type="button"
            className="h-11 rounded-md border bg-card px-4 text-sm outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            Tab キーで見ると、この輪郭（ring 色）が出る
          </button>
        </div>
      </section>
    </div>
  );
}

const meta = {
  title: 'Foundations/Tokens',
  component: Tokens,
  parameters: { layout: 'padded' },
  tags: ['!autodocs'],
} satisfies Meta<typeof Tokens>;

export default meta;

export const Overview: StoryObj<typeof meta> = {};
