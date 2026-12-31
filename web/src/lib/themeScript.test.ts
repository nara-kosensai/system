// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { runInThisContext } from 'node:vm';
import { beforeEach, describe, expect, it } from 'vitest';

/** public/theme.js は描画の前に読む素の JS。ここでは実際のファイルを、偽の matchMedia で動かす */
const source = readFileSync(resolve(import.meta.dirname, '../../public/theme.js'), 'utf8');

type Fake = { matches: boolean; listeners: Array<() => void> };
let media: Fake;

function load() {
  runInThisContext(source);
}

describe('theme.js', () => {
  beforeEach(() => {
    window.localStorage.clear();
    document.documentElement.className = '';
    document.head.innerHTML = '<meta name="theme-color" content="#1f7a38">';
    media = { matches: false, listeners: [] };
    window.matchMedia = ((query: string) => ({
      get matches() {
        return media.matches;
      },
      media: query,
      addEventListener: (_: string, fn: () => void) => media.listeners.push(fn),
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
  });

  const isDark = () => document.documentElement.classList.contains('dark');
  const meta = () => document.querySelector('meta[name="theme-color"]')?.getAttribute('content');

  it('既定（system）は端末の設定に合わせる', () => {
    media.matches = true;
    load();
    expect(isDark()).toBe(true);
    expect(meta()).toBe('#171717');
  });

  it('system で端末がライトなら、ライト（theme-color は緑）', () => {
    load();
    expect(isDark()).toBe(false);
    expect(meta()).toBe('#1f7a38');
  });

  it('保存された値を優先する', () => {
    media.matches = true;
    window.localStorage.setItem('hr:theme', 'light');
    load();
    expect(isDark()).toBe(false);
  });

  it('不正な値は system として扱う', () => {
    media.matches = true;
    window.localStorage.setItem('hr:theme', 'purple');
    load();
    expect(isDark()).toBe(true);
  });

  it('hr:theme の CustomEvent の detail で切り替える（保存できなくても）', () => {
    load();
    window.dispatchEvent(new CustomEvent('hr:theme', { detail: 'dark' }));
    expect(isDark()).toBe(true);
    expect(meta()).toBe('#171717');
    window.dispatchEvent(new CustomEvent('hr:theme', { detail: 'light' }));
    expect(isDark()).toBe(false);
  });

  it('別のタブの storage の変更に追従する', () => {
    load();
    window.localStorage.setItem('hr:theme', 'dark');
    window.dispatchEvent(new StorageEvent('storage', { key: 'hr:theme' }));
    expect(isDark()).toBe(true);
  });

  it('端末の配色が変わったら、system のときだけ追従する', () => {
    window.localStorage.setItem('hr:theme', 'light');
    load();
    media.matches = true;
    media.listeners.forEach((fn) => fn());
    expect(isDark()).toBe(false);
    window.localStorage.removeItem('hr:theme');
    media.listeners.forEach((fn) => fn());
    expect(isDark()).toBe(true);
  });
});
