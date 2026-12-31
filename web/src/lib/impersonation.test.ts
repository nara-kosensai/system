// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fetchMe, forgetMe } from '@/api';
import { ProblemError, v1 } from '@/lib/auth';
import { setSession, tellOtherTabs, useImpersonation, watchOtherTabs } from '@/lib/impersonation';
import { TEXTS } from '@/lib/texts';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

beforeEach(() => {
  forgetMe();
  localStorage.clear();
  setSession(null);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe('代理操作の印と、/api/me の応答', () => {
  it('代理操作のときは、相手の名前と元の管理者を印にし、初回確認は済みとして扱う', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            id: 7,
            email: 'sato@example.com',
            name: '佐藤 花子',
            isAdmin: false,
            confirmed: false,
            impersonator: { id: 'u9', name: '管理者' },
          }),
        ),
      ),
    );
    const { result } = renderHook(() => useImpersonation());
    const me = await fetchMe();
    expect(me?.confirmed).toBe(true);
    expect(me?.impersonator).toEqual({ id: 'u9', name: '管理者' });
    expect(result.current).toEqual({ name: '佐藤 花子', by: { id: 'u9', name: '管理者' } });
  });

  it('代理操作でないときは、印は null のまま（確認が済んでいなければ、そのまま）', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({ id: 1, email: 'a@example.com', name: '山田', isAdmin: true, confirmed: false }),
        ),
      ),
    );
    const { result } = renderHook(() => useImpersonation());
    const me = await fetchMe();
    expect(me?.confirmed).toBe(false);
    expect(result.current).toBeNull();
  });

  it('印は、見えている画面の上に出る（setSession で変わると、読み取りの側も変わる）', () => {
    const { result } = renderHook(() => useImpersonation());
    act(() =>
      setSession({
        id: 1,
        email: 'a',
        name: '佐藤',
        isAdmin: false,
        confirmed: true,
        impersonator: { id: 'u9', name: '管理者' },
      }),
    );
    expect(result.current?.name).toBe('佐藤');
    act(() => setSession(null));
    expect(result.current).toBeNull();
  });
});

describe('代理操作の中で禁止の操作（403 impersonation-forbidden）', () => {
  it('本人だけができる、という文を出す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json(
            {
              type: 'https://kosensai.example/problems/impersonation-forbidden',
              title: 'forbidden',
            },
            403,
          ),
        ),
      ),
    );
    const err = await v1('/admin/users', 'POST').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ProblemError);
    expect((err as ProblemError).problem).toBe('impersonation-forbidden');
    expect((err as ProblemError).message).toBe(TEXTS.auth.impersonationForbidden);
  });

  it('圏外で控えを返すときも、代理操作の印を出す', async () => {
    const body = {
      id: 7,
      email: 'sato@example.com',
      name: '佐藤 花子',
      isAdmin: false,
      confirmed: true,
      impersonator: { id: 'u9', name: '管理者' },
    };
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(json(body)));
    await fetchMe();
    forgetMe();
    setSession(null);
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
    const { result } = renderHook(() => useImpersonation());
    await act(async () => {
      await fetchMe();
    });
    expect(result.current?.name).toBe('佐藤 花子');
  });

  it('自分のタブの知らせでは読み込み直さず、ほかのタブの知らせで読み込み直す', () => {
    const open: { onmessage?: (e: { data: unknown }) => void }[] = [];
    class Fake {
      onmessage?: (e: { data: unknown }) => void;
      constructor() {
        open.push(this);
      }
      postMessage(data: unknown) {
        open.forEach((c) => c !== this && c.onmessage?.({ data }));
      }
      close() {}
    }
    vi.stubGlobal('BroadcastChannel', Fake);
    const reload = vi.fn();
    watchOtherTabs(reload);
    tellOtherTabs();
    expect(reload).not.toHaveBeenCalled();
    new Fake().postMessage('ほかのタブ');
    expect(reload).toHaveBeenCalledOnce();
  });
});
