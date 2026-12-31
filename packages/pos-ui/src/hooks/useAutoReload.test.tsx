// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, renderHook } from '@testing-library/react';
import { entryOf, useAutoReload } from './useAutoReload';

const html = (v: string) =>
  `<!doctype html><script type="module" crossorigin src="/assets/index-${v}.js"></script>`;

describe('新しい版の読み込み直し（useAutoReload）', () => {
  let served = 'new';
  beforeEach(() => {
    served = 'new';
    vi.useFakeTimers();
    sessionStorage.clear();
    const script = document.createElement('script');
    script.type = 'text/plain'; // jsdom に読み込ませない
    script.setAttribute('src', '/assets/index-old.js');
    document.head.append(script);
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(html(served)))),
    );
  });
  afterEach(() => {
    cleanup();
    document.head.innerHTML = '';
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
  const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

  it('入口のスクリプトを読む', () => {
    expect(entryOf(html('abc'))).toBe('/assets/index-abc.js');
    expect(entryOf('<script type="module" src="/src/main.tsx"></script>')).toBeNull();
  });

  it('注文の途中では待ち、手が空いてから1回だけ読み込み直す', async () => {
    const reload = vi.fn();
    const { rerender, unmount } = renderHook(({ idle }) => useAutoReload(idle, reload), {
      initialProps: { idle: false },
    });
    await wait(6 * 60_000);
    expect(reload).not.toHaveBeenCalled();
    rerender({ idle: true });
    await wait(11_000);
    expect(reload).toHaveBeenCalledTimes(1);

    // 読み込み直しても古い版だったときに、繰り返さない
    unmount();
    renderHook(() => useAutoReload(true, reload));
    await wait(20 * 60_000);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('同じ版なら何もしない', async () => {
    served = 'old';
    const reload = vi.fn();
    renderHook(() => useAutoReload(true, reload));
    await wait(20 * 60_000);
    expect(reload).not.toHaveBeenCalled();
  });
});
