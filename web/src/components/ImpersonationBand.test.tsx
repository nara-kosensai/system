// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Me } from '@/api';
import { setSession } from '@/lib/impersonation';
import { ProblemError, v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { ImpersonationBand } from './ImpersonationBand';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));

const T = TEXTS.impersonation;
const base: Me = {
  id: 1,
  email: 'a@example.com',
  name: '山田 太郎',
  isAdmin: false,
  confirmed: true,
};
const asOther: Me = { ...base, name: '佐藤 花子', impersonator: { id: 'u9', name: '管理者' } };

/** 印を変える（画面の外から変わるので、act で包む） */
const setTo = (me: Me | null) => {
  act(() => setSession(me));
};

let assign: ReturnType<typeof vi.fn>;
beforeEach(() => {
  vi.clearAllMocks();
  // 別のタブへの知らせは、この試験では使わない（同じ試験の中で読み込み直さないように）
  vi.stubGlobal('BroadcastChannel', undefined);
  assign = vi.fn();
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: { ...window.location, assign },
  });
  setSession(null);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setSession(null);
});

describe('代理操作の帯（管理者が人として操作する）', () => {
  it('代理操作のときだけ、相手と管理者の名前を出す（role=status）', () => {
    render(<ImpersonationBand />);
    expect(screen.queryByRole('status')).toBeNull();
    setTo(asOther);
    expect(screen.getByRole('status')).toHaveTextContent(T.band('佐藤 花子', '管理者'));
  });

  it('代理操作が終わると消える', () => {
    render(<ImpersonationBand />);
    setTo(asOther);
    expect(screen.getByRole('status')).toBeInTheDocument();
    setTo(base);
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('自分に戻る: DELETE を呼び、/admin/people へ移る', async () => {
    vi.mocked(v1).mockResolvedValue(undefined);
    render(<ImpersonationBand />);
    setTo(asOther);
    await userEvent.click(screen.getByRole('button', { name: T.returnButton }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/admin/people'));
    expect(v1).toHaveBeenCalledWith('/me/impersonation', 'DELETE');
  });

  it('戻れなかったら、帯の中に理由を出し、ボタンを押し直せる', async () => {
    vi.mocked(v1).mockRejectedValue(new ProblemError('戻れませんでした', 500, 'internal'));
    render(<ImpersonationBand />);
    setTo(asOther);
    await userEvent.click(screen.getByRole('button', { name: T.returnButton }));
    expect(await screen.findByText('戻れませんでした')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('戻れませんでした');
    expect(assign).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: T.returnButton })).toBeEnabled();
  });
});
