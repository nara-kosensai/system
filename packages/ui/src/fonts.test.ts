import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const styles = readFileSync(path.join(import.meta.dirname, 'styles.css'), 'utf8');
const fonts = readFileSync(path.join(import.meta.dirname, 'fonts.css'), 'utf8');

/** --kosensai-font-sans の値を、家族名の並びにする（引用符は外す） */
function sansStack(): string[] {
  const m = /--kosensai-font-sans:\s*([^;]+);/.exec(fonts);
  if (!m) throw new Error('--kosensai-font-sans is missing in fonts.css');
  return m[1]!.split(',').map((s) => s.trim().replace(/^['"]|['"]$/g, ''));
}

describe('--kosensai-font-sans（本文の font stack）', () => {
  it('約物（YakuHanJP）を先頭に、次に欧文（Inter）、和文の残り（Noto Sans JP）', () => {
    expect(sansStack().slice(0, 3)).toEqual([
      'YakuHanJP',
      'Inter Variable',
      'Noto Sans JP Variable',
    ]);
  });

  it('読み込めないときの fallback は system-ui を含み、sans-serif で終わる', () => {
    const stack = sansStack();
    expect(stack.indexOf('system-ui')).toBeGreaterThan(2);
    expect(stack.at(-1)).toBe('sans-serif');
  });

  it('fonts.css は3つの字体のパッケージを読む', () => {
    expect(fonts).toContain("@import '@fontsource-variable/inter';");
    expect(fonts).toContain("@import '@fontsource-variable/noto-sans-jp';");
    expect(fonts).toContain("@import 'yakuhanjp/dist/css/yakuhanjp.css';");
  });

  it('styles.css は fonts.css を読み、--font-sans はその並びを使う', () => {
    expect(styles).toContain("@import './fonts.css';");
    expect(styles).toContain('--font-sans: var(--kosensai-font-sans);');
  });

  it('どの字体の @font-face も font-display: swap（読み込み中に文字を隠さない）', () => {
    const req = createRequire(import.meta.url);
    for (const pkg of [
      '@fontsource-variable/inter/index.css',
      '@fontsource-variable/noto-sans-jp/index.css',
      'yakuhanjp/dist/css/yakuhanjp.css',
    ]) {
      const css = readFileSync(req.resolve(pkg), 'utf8');
      const faces = css.match(/@font-face/g)?.length ?? 0;
      const swaps = css.match(/font-display:\s*swap/g)?.length ?? 0;
      expect(faces, pkg).toBeGreaterThan(0);
      expect(swaps, pkg).toBe(faces);
    }
  });
});
