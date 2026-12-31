// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { AdminBuddycom, type AdminBuddycomData } from './AdminBuddycom';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  buddycomApi: { reveal: vi.fn(), preview: vi.fn(), import: vi.fn(), saveAccount: vi.fn() },
}));
import { buddycomApi } from '../api';
import { TEXTS } from '@/lib/texts';

const data: AdminBuddycomData = {
  departments: [
    { id: 1, name: '総務部' },
    { id: 2, name: '放送部' },
  ],
  status: {
    summary: { accounts: 3, matched: 2, viewed: 1, unviewed: 1 },
    users: [
      {
        userId: 1,
        name: '山田',
        studentNo: '10001',
        departmentIds: [1],
        state: 'viewed',
        firstViewedAt: '2026-10-12T00:00:00Z',
      },
      {
        userId: 2,
        name: '鈴木',
        studentNo: '10002',
        departmentIds: [2],
        state: 'unviewed',
        firstViewedAt: null,
      },
      {
        userId: 3,
        name: '佐藤',
        studentNo: null,
        departmentIds: [1],
        state: 'none',
        firstViewedAt: null,
      },
    ],
  },
};

const show = () =>
  renderRoute('/admin/buddycom', {
    path: '/admin/buddycom',
    element: <AdminBuddycom />,
    loaderData: data,
  });

describe('Buddycom ログイン情報の登録・閲覧', () => {
  beforeEach(() => vi.clearAllMocks());
  afterEach(cleanup);

  it('件数のまとめと、ユーザーの表（名前・学籍番号・部門・状態・初回表示）を出す', async () => {
    show();
    expect(await screen.findByRole('heading', { name: 'Buddycom' })).toBeTruthy();
    const usersTable = screen
      .getAllByRole('table')
      .find((t) => within(t).queryByText(TEXTS.adminBuddycom.firstShown));
    expect(usersTable).toBeTruthy();
    expect(
      within(usersTable!)
        .getAllByRole('columnheader')
        .map((h) => h.textContent),
    ).toEqual(['名前', '学籍番号', '部門', '状態', TEXTS.adminBuddycom.firstShown, '操作']);
    const row = screen.getByText('山田').closest('tr')!;
    expect(within(row).getByText('10001')).toBeTruthy();
    expect(within(row).getByText('総務部')).toBeTruthy();
    expect(within(row).getByText(TEXTS.adminBuddycom.shown)).toBeTruthy();
    expect(
      within(screen.getByText('佐藤').closest('tr')!).getByText(TEXTS.adminBuddycom.unregistered),
    ).toBeTruthy();
  });

  it('配布期間の画面へ移れる', async () => {
    show();
    expect(await screen.findByRole('tab', { name: TEXTS.buddycomPeriod.period })).toBeTruthy();
  });

  it('アカウントのない人には「確認」がない。押すと、表示を押すまでパスワードを取りに行かない', async () => {
    vi.mocked(buddycomApi.reveal).mockResolvedValue({
      loginId: '10002@nara-k.ac.jp',
      password: 'secret-pass',
    });
    show();
    await screen.findByText('鈴木');
    expect(
      within(screen.getByText('佐藤').closest('tr')!).queryByRole('button', {
        name: /ログイン情報/,
      }),
    ).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminBuddycom.loginInfoFor('鈴木') }));
    expect(buddycomApi.reveal).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.show }));
    await waitFor(() => expect(buddycomApi.reveal).toHaveBeenCalledWith(2));
    expect(await screen.findByText('10002@nara-k.ac.jp')).toBeTruthy();
    expect(screen.queryByText('secret-pass')).toBeNull(); // 伏せ字のまま
  });

  it('学籍番号のある人は、CSV なしでパスワードを個別に登録できる', async () => {
    vi.mocked(buddycomApi.saveAccount).mockResolvedValue({ ok: true, loginId: 'x' });
    show();
    await screen.findByText('鈴木');
    expect(
      within(screen.getByText('佐藤').closest('tr')!).queryByRole('button', {
        name: /ログイン情報/,
      }),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole('button', { name: TEXTS.adminBuddycom.overwriteOneFor('鈴木') }),
    );
    fireEvent.change(await screen.findByLabelText(TEXTS.buddycomCard.loginId), {
      target: { value: 'custom@example.test' },
    });
    fireEvent.change(await screen.findByLabelText(TEXTS.buddycomCard.initialPassword), {
      target: { value: 'new-pass' },
    });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.register }));
    await waitFor(() =>
      expect(buddycomApi.saveAccount).toHaveBeenCalledWith(2, {
        password: 'new-pass',
        loginId: 'custom@example.test',
      }),
    );
  });

  it('学籍番号のない人は、ログインIDを入れないと登録できない', async () => {
    vi.mocked(buddycomApi.saveAccount).mockResolvedValue({ ok: true, loginId: 'x' });
    show();
    fireEvent.click(
      await screen.findByRole('button', { name: TEXTS.adminBuddycom.registerOneFor('佐藤') }),
    );
    fireEvent.change(await screen.findByLabelText(TEXTS.buddycomCard.initialPassword), {
      target: { value: 'pw' },
    });
    expect(screen.getByRole('button', { name: TEXTS.common.register })).toHaveProperty(
      'disabled',
      true,
    );
    fireEvent.change(screen.getByLabelText(TEXTS.buddycomCard.loginId), {
      target: { value: 'sato@example.test' },
    });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.register }));
    await waitFor(() =>
      expect(buddycomApi.saveAccount).toHaveBeenCalledWith(3, {
        password: 'pw',
        loginId: 'sato@example.test',
      }),
    );
  });

  it('名前・学籍番号で絞り込める', async () => {
    show();
    await screen.findByText('山田');
    fireEvent.change(screen.getByLabelText(TEXTS.adminBuddycom.searchByNameOrId), {
      target: { value: '10002' },
    });
    await waitFor(() => expect(screen.queryByText('山田')).toBeNull());
    expect(screen.getByText('鈴木')).toBeTruthy();
  });
});
