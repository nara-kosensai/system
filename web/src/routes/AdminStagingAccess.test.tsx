// @vitest-environment jsdom
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Toaster } from '@kosensai/ui';
import type { StagingAccessGroup } from '@/lib/stagingAccess';
import { renderRoute } from '@/test/renderRoute';
import { TEXTS } from '@/lib/texts';
import { AdminStagingAccess } from './AdminStagingAccess';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { ProblemError, v1 } from '@/lib/auth';

const T = TEXTS.stagingAccess;
const HANAKO = {
  personId: 'p1',
  displayName: '奈良 花子',
  email: 'hanako@example.test',
  active: true,
  addedAt: '2026-12-29T01:00:00Z',
};
const GROUP: StagingAccessGroup = {
  id: 'g1',
  name: '全ステージング',
  syncedAt: '2026-12-29T01:00:00Z',
  members: [HANAKO],
  guests: [],
};
const HIT = {
  id: 'p2',
  displayName: '高専 太郎',
  email: 'taro@example.test',
  affiliation: 'student',
};

const open = (groups: StagingAccessGroup[]) =>
  renderRoute('/admin/staging-access', {
    path: '/admin/staging-access',
    element: (
      <>
        <AdminStagingAccess />
        <Toaster />
      </>
    ),
    loaderData: { groups },
  });
const calls = (method: string) => vi.mocked(v1).mock.calls.filter(([, m]) => m === method);
let change: () => Promise<unknown>;

const pick = async () => {
  await userEvent.type(await screen.findByRole('combobox', { name: T.find }), '太郎');
  await userEvent.click(await screen.findByRole('option', { name: /高専 太郎/ }));
};

describe('ステージングに入れる人', () => {
  afterEach(cleanup);
  beforeEach(() => {
    change = () => Promise.resolve(GROUP);
    vi.mocked(v1).mockReset();
    vi.mocked(v1).mockImplementation((path: string, method = 'GET') => {
      if (path.startsWith('/people/search')) return Promise.resolve([HIT]);
      if (path.startsWith('/people/photos')) return Promise.resolve([]);
      return method === 'GET' ? Promise.resolve(undefined) : change();
    });
  });

  it('設定がなければ、使えないことを出す', async () => {
    open([]);
    expect(await screen.findByText(T.notConfigured)).toBeTruthy();
    expect(screen.queryByRole('combobox')).toBeNull();
  });

  it('人を探して足す', async () => {
    open([GROUP]);
    await pick();
    await waitFor(() =>
      expect(calls('PUT').map(([p]) => p)).toEqual(['/staging-access/g1/members/p2']),
    );
    expect(await screen.findByText(T.added('高専 太郎'))).toBeTruthy();
  });

  it('確かめてから外す', async () => {
    open([GROUP]);
    const name = T.removeLabel('奈良 花子', GROUP.name);
    await userEvent.click(await screen.findByRole('button', { name }));
    const dialog = await screen.findByRole('alertdialog');
    expect(calls('DELETE')).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: T.remove }));
    await waitFor(() =>
      expect(calls('DELETE').map(([p]) => p)).toEqual(['/staging-access/g1/members/p1']),
    );
  });

  it('反映できなかったときは、成功と言わない', async () => {
    change = () => Promise.resolve({ ...GROUP, syncError: 'unavailable' });
    open([GROUP]);
    await pick();
    expect(await screen.findByText(T.syncFailedTitle)).toBeTruthy();
    expect(screen.queryByText(T.added('高専 太郎'))).toBeNull();
  });

  it('反映の失敗の理由と、やり直しのボタンを出す', async () => {
    open([{ ...GROUP, syncError: 'auth' }]);
    expect(await screen.findByText(T.syncFailed.auth)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: T.resync }));
    await waitFor(() => expect(calls('POST').map(([p]) => p)).toEqual(['/staging-access/g1/sync']));
  });

  it('停止中の人は足せない理由を日本語で出す', async () => {
    change = () => Promise.reject(new ProblemError('inactive', 409, 'person-inactive'));
    open([GROUP]);
    await pick();
    expect(await screen.findByText(T.personInactive)).toBeTruthy();
  });

  it('一覧の停止中の人に印を付ける', async () => {
    open([{ ...GROUP, members: [{ ...HANAKO, active: false }] }]);
    expect(await screen.findByText(T.inactive)).toBeTruthy();
  });
});

describe('KOS に登録していない外部の人（ステージング）', () => {
  afterEach(cleanup);
  const GUEST = {
    id: 'gu1',
    name: '外部 次郎',
    email: 'jiro@example.test',
    active: true,
    addedAt: '2026-12-29T01:00:00Z',
  };
  beforeEach(() => {
    change = () => Promise.resolve(GROUP);
    vi.mocked(v1).mockReset();
    vi.mocked(v1).mockImplementation((path: string, method = 'GET') => {
      if (path.startsWith('/people/search')) return Promise.resolve([HIT]);
      if (path.startsWith('/people/photos')) return Promise.resolve([]);
      return method === 'GET' ? Promise.resolve(undefined) : change();
    });
  });

  /** 外部の人の欄に、名前とメールを入れる */
  const fillGuest = async (name: string, email: string) => {
    await userEvent.type(await screen.findByLabelText(T.guestName), name);
    await userEvent.type(screen.getByLabelText(T.guestEmail), email);
  };

  it('名前とメールで追加する。送ったあと、欄は空に戻る', async () => {
    open([GROUP]);
    await fillGuest('次郎', 'jiro@example.test');
    await userEvent.type(screen.getByLabelText(T.guestEmail), '{enter}');
    await waitFor(() =>
      expect(calls('POST').map(([p, , body]) => [p, body])).toEqual([
        ['/staging-access/g1/guests', { name: '次郎', email: 'jiro@example.test' }],
      ]),
    );
    expect(await screen.findByText(T.guestAdded('次郎'))).toBeTruthy();
    expect(screen.getByLabelText(T.guestName)).toHaveValue('');
    expect(screen.getByLabelText(T.guestEmail)).toHaveValue('');
  });

  it('同じメールの人が KOS にいたら、探して追加するよう出し、入力は残す', async () => {
    change = () => Promise.reject(new ProblemError('', 409, 'person-exists'));
    open([GROUP]);
    await fillGuest('次郎', 'hanako@example.test');
    await userEvent.click(screen.getByRole('button', { name: T.guestAdd }));
    expect(await screen.findByText(T.guestPersonExists)).toBeTruthy();
    expect(screen.getByLabelText(T.guestName)).toHaveValue('次郎');
    expect(screen.getByLabelText(T.guestEmail)).toHaveValue('hanako@example.test');
  });

  it('名前かメールが不正なら、確認を促す（422）', async () => {
    change = () => Promise.reject(new ProblemError('', 422, 'invalid'));
    open([GROUP]);
    await fillGuest('次郎', 'x@example.test');
    await userEvent.click(screen.getByRole('button', { name: T.guestAdd }));
    expect(await screen.findByText(T.guestInvalid)).toBeTruthy();
  });

  it('外部の人を外すときも、確かめてから外す', async () => {
    open([{ ...GROUP, guests: [GUEST] }]);
    await userEvent.click(
      await screen.findByRole('button', { name: T.removeLabel('外部 次郎', GROUP.name) }),
    );
    const dialog = await screen.findByRole('alertdialog');
    expect(calls('DELETE')).toEqual([]);
    await userEvent.click(within(dialog).getByRole('button', { name: T.remove }));
    await waitFor(() =>
      expect(calls('DELETE').map(([p]) => p)).toEqual(['/staging-access/g1/guests/gu1']),
    );
  });

  it('KOS の人と外部の人は同じ一覧に並べ、外部には「外部」の印を付ける。停止中は停止中の印', async () => {
    open([{ ...GROUP, guests: [{ ...GUEST, active: false }] }]);
    const list = await screen.findByRole('list', { name: GROUP.name });
    expect(within(list).getByText(HANAKO.displayName)).toBeTruthy();
    expect(within(list).getByText(GUEST.name)).toBeTruthy();
    expect(within(list).getByText(T.guestBadge)).toBeTruthy();
    expect(within(list).getAllByText(T.inactive)).toHaveLength(1);
    expect(within(list).queryAllByText(T.guestBadge)).toHaveLength(1);
  });

  it('人数は、KOS の人と外部の人の合計', async () => {
    open([{ ...GROUP, guests: [GUEST] }]);
    expect(await screen.findByText(TEXTS.adminStagingAccess.countPeople(2))).toBeTruthy();
  });
});
