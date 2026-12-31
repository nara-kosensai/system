// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { AdminUsers, type AdminUsersData } from './AdminUsers';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  adminApi: {
    ...(await orig<typeof import('../api')>()).adminApi,
    updateUser: vi.fn(() => Promise.resolve({})),
  },
}));
import { adminApi } from '../api';
import { TEXTS } from '@/lib/texts';
import { GROUP_LABEL } from '@/lib/groups';

const user = (id: number, name: string, isAdmin = false) => ({
  id,
  email: `u${id}@example.test`,
  name,
  isAdmin,
  targetMinutes: null,
  maxMinutes: null,
  groups: [],
  roles: [
    {
      departmentId: 1,
      requiresAvailability: true,
      kind: 'general' as const,
      position: null,
      unitId: null,
    },
  ],
});
const data: AdminUsersData = {
  departments: [{ id: 1, name: '総務部' }],
  units: [],
  users: [user(1, '管理太郎', true), user(2, '山田'), user(3, '鈴木')],
  activation: {
    now: '2026-11-01T00:00:00Z',
    departments: [],
    users: [
      { userId: 1, activatedAt: null, status: 'active', via: 'admin', at: null },
      { userId: 2, activatedAt: null, status: 'inactive', via: null, at: null },
      {
        userId: 3,
        activatedAt: '2026-10-01T00:00:00Z',
        status: 'active',
        via: 'user',
        at: '2026-10-01T00:00:00Z',
      },
    ],
  },
};
const show = () =>
  renderRoute('/admin/people', {
    path: '/admin/people',
    element: <AdminUsers />,
    loaderData: data,
  });
// 画面幅で出し分けるため、一覧は2つ（スマホ用・PC用）描画される
const box = (name: string) => screen.getAllByRole('checkbox', { name })[0]!;

describe('ユーザーの一覧のアクティベート', () => {
  beforeEach(() => vi.clearAllMocks());
  const row = (name: string) => within(screen.getAllByText(name)[1]!.closest('tr')!);
  const names = () =>
    within(screen.getByRole('table'))
      .getAllByRole('row')
      .slice(1)
      .map((r) => ['管理太郎', '山田', '鈴木'].find((n) => r.textContent.includes(n)));

  it('✓（有効）か ✗（無効）で出し、一覧では変えられない', async () => {
    show();
    await screen.findAllByText('山田');
    expect(row('鈴木').getByRole('img', { name: TEXTS.common.enabled })).toBeTruthy();
    expect(row('山田').getByRole('img', { name: TEXTS.common.disabled })).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: TEXTS.activation.now })).toBeNull();
  });

  it('有効・無効・すべてで絞り込める', async () => {
    show();
    await screen.findAllByText('山田');
    const pick = async (name: string) => {
      await userEvent.click(
        screen.getByRole('combobox', { name: TEXTS.adminUsers.activationFilter }),
      );
      await userEvent.click(await screen.findByRole('option', { name }));
    };
    expect(names()).toHaveLength(3);
    await pick(TEXTS.common.disabled);
    await waitFor(() => expect(names()).toEqual(['山田']));
    await pick(TEXTS.common.enabled);
    await waitFor(() => expect(names().sort()).toEqual(['管理太郎', '鈴木'].sort()));
    await pick(TEXTS.adminUsers.activationAll);
    await waitFor(() => expect(names()).toHaveLength(3));
  });
});

describe('所属の絞り込み', () => {
  beforeEach(() => vi.clearAllMocks());
  const byGroup: AdminUsersData = {
    ...data,
    users: [
      user(1, '管理太郎', true),
      { ...user(2, '山田'), roles: [], groups: [{ code: 'executive', title: '会長' }] },
      { ...user(3, '鈴木'), groups: [{ code: 'broadcast', title: '' }] },
    ],
  };
  const names = () =>
    within(screen.getByRole('table'))
      .getAllByRole('row')
      .slice(1)
      .map((r) => ['管理太郎', '山田', '鈴木'].find((n) => r.textContent.includes(n)));
  const pick = async (name: string) => {
    await userEvent.click(screen.getByRole('combobox', { name: TEXTS.adminUsers.groupFilter }));
    await userEvent.click(await screen.findByRole('option', { name }));
  };

  it('高実（部門の所属がある人）・執行部・放送部で絞り込める。役職は一覧に出す', async () => {
    renderRoute('/admin/people', {
      path: '/admin/people',
      element: <AdminUsers />,
      loaderData: byGroup,
    });
    await screen.findAllByText('山田');
    expect(names()).toHaveLength(3);
    expect(screen.getAllByText('執行部（会長）').length).toBeGreaterThan(0);
    await pick(GROUP_LABEL.committee);
    await waitFor(() => expect(names().sort()).toEqual(['管理太郎', '鈴木'].sort()));
    await pick(GROUP_LABEL.executive);
    await waitFor(() => expect(names()).toEqual(['山田']));
    await pick(GROUP_LABEL.broadcast);
    await waitFor(() => expect(names()).toEqual(['鈴木']));
    await pick(TEXTS.adminUsers.groupAll);
    await waitFor(() => expect(names()).toHaveLength(3));
  });
});

describe('課・班への一括登録', () => {
  beforeEach(() => vi.clearAllMocks());
  const withUnits: AdminUsersData = {
    ...data,
    units: [{ id: 10, departmentId: 1, name: '会計課' }],
  };
  const open = (url: string) =>
    renderRoute(url, { path: '/admin/people', element: <AdminUsers />, loaderData: withUnits });

  it('部門で絞り込んでいるときだけ、選んだ人をまとめて課・班に登録できる', async () => {
    open('/admin/people?dept=1');
    await screen.findAllByText('山田');
    fireEvent.click(box(TEXTS.common.selectItem('山田')));
    fireEvent.click(box(TEXTS.common.selectItem('鈴木')));
    await userEvent.click(
      screen.getByRole('combobox', { name: TEXTS.common.divisionsOf('総務部') }),
    );
    await userEvent.click(await screen.findByRole('option', { name: '会計課' }));
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminUsers.registerDepartment }));
    await waitFor(() => expect(adminApi.updateUser).toHaveBeenCalledTimes(2));
    expect(adminApi.updateUser).toHaveBeenCalledWith(
      2,
      expect.objectContaining({
        roles: [expect.objectContaining({ departmentId: 1, unitId: 10 })],
      }),
    );
  });

  it('部門で絞り込んでいないときは出ない', async () => {
    open('/admin/people');
    await screen.findAllByText('山田');
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: TEXTS.adminUsers.registerDepartment })).toBeNull();
  });
});
