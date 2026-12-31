// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUser } from '../api';
import { renderRoute } from '../test/renderRoute';
import { AdminDepartments, type AdminDepartmentsData } from './AdminDepartments';

vi.mock('../api', async (orig) => {
  const api = await orig<typeof import('../api')>();
  return {
    ...api,
    unitApi: {
      ...api.unitApi,
      create: vi.fn(() => Promise.resolve({})),
      remove: vi.fn(() => Promise.resolve({ ok: true })),
    },
  };
});
import { unitApi } from '../api';
import { TEXTS } from '@/lib/texts';

const member = (unitId: number | null): AdminUser => ({
  id: 2,
  email: 'yamada@example.test',
  name: '山田',
  isAdmin: false,
  targetMinutes: null,
  maxMinutes: null,
  groups: [],
  roles: [{ departmentId: 1, requiresAvailability: true, kind: 'general', position: null, unitId }],
});
const data = (users: AdminUser[]): AdminDepartmentsData => ({
  departments: [{ id: 1, name: '総務部' }],
  units: [
    { id: 10, departmentId: 1, name: '会計課' },
    { id: 11, departmentId: 1, name: '広報班' },
  ],
  users,
  slots: [],
});
const openUnits = async (users: AdminUser[]) => {
  renderRoute('/admin/departments', {
    path: '/admin/departments',
    element: <AdminDepartments />,
    loaderData: data(users),
  });
  fireEvent.click(await screen.findByRole('button', { name: '課・班' }));
  return within(await screen.findByRole('dialog', { name: TEXTS.common.divisionsOf('総務部') }));
};

describe('部門の課・班', () => {
  beforeEach(() => vi.clearAllMocks());

  it('一覧に部門の課・班を表示する', async () => {
    renderRoute('/admin/departments', {
      path: '/admin/departments',
      element: <AdminDepartments />,
      loaderData: data([]),
    });
    expect(await screen.findByText('会計課、広報班')).toBeTruthy();
  });

  it('課・班を追加できる', async () => {
    const dialog = await openUnits([]);
    fireEvent.change(dialog.getByLabelText(TEXTS.adminDepartments.newNamePlaceholder), {
      target: { value: '庶務課' },
    });
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.add }));
    await waitFor(() => expect(unitApi.create).toHaveBeenCalledWith(1, '庶務課'));
  });

  it('所属者がいる課・班には削除ボタンを出さない', async () => {
    const dialog = await openUnits([member(10)]);
    const rows = dialog.getAllByRole('listitem');
    expect(within(rows[0]!).getByText('1人')).toBeTruthy();
    expect(within(rows[0]!).queryByRole('button', { name: TEXTS.common.delete })).toBeNull();
    expect(within(rows[1]!).getByRole('button', { name: TEXTS.common.delete })).toBeTruthy();
  });
});
