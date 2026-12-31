// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getTheme, setTheme, useTheme } from './theme';

describe('theme', () => {
  beforeEach(() => {
    setTheme('system');
    window.localStorage.clear();
  });

  it('既定は端末に合わせる', () => {
    expect(getTheme()).toBe('system');
  });

  it('選んだ値を保存し、system は保存を消す', () => {
    setTheme('dark');
    expect(window.localStorage.getItem('hr:theme')).toBe('dark');
    expect(getTheme()).toBe('dark');
    setTheme('system');
    expect(window.localStorage.getItem('hr:theme')).toBeNull();
  });

  it('切り替えを CustomEvent で知らせる（detail が選択値）', () => {
    const seen: unknown[] = [];
    const onEvent = (e: Event) => seen.push((e as CustomEvent).detail);
    window.addEventListener('hr:theme', onEvent);
    setTheme('light');
    window.removeEventListener('hr:theme', onEvent);
    expect(seen).toEqual(['light']);
  });

  it('保存できない環境でも、選んだ値を使う', () => {
    const spy = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota');
    });
    try {
      setTheme('dark');
      expect(getTheme()).toBe('dark');
    } finally {
      spy.mockRestore();
    }
  });

  it('useTheme は切り替えに追従し、別タブの変更にも追従する', () => {
    const { result } = renderHook(() => useTheme());
    expect(result.current).toBe('system');
    act(() => setTheme('dark'));
    expect(result.current).toBe('dark');
    act(() => {
      window.localStorage.setItem('hr:theme', 'light');
      window.dispatchEvent(new StorageEvent('storage', { key: 'hr:theme' }));
    });
    expect(result.current).toBe('light');
  });
});
