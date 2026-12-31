// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUser, Unit } from '../api';
import { renderRoute } from '../test/renderRoute';
import { AdminUsers, type AdminUsersData } from './AdminUsers';
import { AdminUserDetail, type AdminUserDetailData } from './AdminUserDetail';

vi.mock('../api', async (orig) => {
  const api = await orig<typeof import('../api')>();
  return {
    ...api,
    adminApi: { ...api.adminApi, updateUser: vi.fn(() => Promise.resolve({})) },
  };
});
import { adminApi } from '../api';
import { TEXTS } from '@/lib/texts';

const user = (over: Partial<AdminUser>): AdminUser => ({
  id: 2,
  email: 'yamada@example.test',
  name: '山田',
  isAdmin: false,
  targetMinutes: 360,
  maxMinutes: 480,
  groups: [],
  roles: [
    { departmentId: 1, requiresAvailability: true, kind: 'general', position: null, unitId: null },
  ],
  ...over,
});
const data = (users: AdminUser[], units: Unit[] = []): AdminUsersData => ({
  departments: [
    { id: 1, name: '総務部' },
    { id: 2, name: '模擬店部' },
  ],
  units,
  users,
  activation: { now: '2026-11-01T00:00:00Z', departments: [], users: [] },
});
const open = async (users: AdminUser[], name: string, units: Unit[] = []) => {
  const d = data(users, units);
  const detail: AdminUserDetailData = {
    user: users[0]!,
    departments: d.departments,
    units: d.units,
    activation: undefined,
    input: null,
    buddycom: null,
    availability: null,
  };
  renderRoute('/admin/people/2', {
    path: '/admin/people/:userId',
    element: <AdminUserDetail />,
    loaderData: detail,
  });
  return await screen.findByDisplayValue(name);
};
const dialog = () => within(document.body);

describe('役職の区分（幹部／一般）', () => {
  beforeEach(() => vi.clearAllMocks());

  it('幹部にしても、希望入力の選択は残る', async () => {
    await open([user({})], '山田');
    expect(dialog().getByRole('checkbox', { name: TEXTS.userForm.requestRequired })).toBeTruthy();
    fireEvent.click(dialog().getByRole('checkbox', { name: '幹部' }));
    expect(
      dialog().getByRole('checkbox', { name: TEXTS.userForm.requestRequired }).ariaChecked,
    ).toBe('true');
  });

  it('すべて幹部でも、勤務時間を入力でき、そのまま保存する', async () => {
    await open([user({})], '山田');
    fireEvent.click(dialog().getByRole('checkbox', { name: '幹部' }));
    expect(dialog().getByLabelText<HTMLInputElement>('目標勤務時間（時間）').value).toBe('6');

    fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(adminApi.updateUser).toHaveBeenCalledWith(
        2,
        expect.objectContaining({
          targetMinutes: 360,
          maxMinutes: 480,
          roles: [
            {
              departmentId: 1,
              requiresAvailability: true,
              kind: 'manager',
              position: null,
              unitId: null,
            },
          ],
        }),
      ),
    );
  });

  it('一般役職が残るなら、勤務時間はそのまま管理する', async () => {
    await open(
      [
        user({
          roles: [
            {
              departmentId: 1,
              requiresAvailability: false,
              kind: 'manager',
              position: null,
              unitId: null,
            },
            {
              departmentId: 2,
              requiresAvailability: true,
              kind: 'general',
              position: null,
              unitId: null,
            },
          ],
        }),
      ],
      '山田',
    );
    expect(dialog().getByLabelText<HTMLInputElement>('目標勤務時間（時間）').value).toBe('6');
    fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(adminApi.updateUser).toHaveBeenCalledWith(
        2,
        expect.objectContaining({ targetMinutes: 360, maxMinutes: 480 }),
      ),
    );
  });

  it('一般に戻しても、希望入力の設定は変わらない', async () => {
    await open(
      [
        user({
          roles: [
            {
              departmentId: 1,
              requiresAvailability: false,
              kind: 'manager',
              position: null,
              unitId: null,
            },
          ],
        }),
      ],
      '山田',
    );
    fireEvent.click(dialog().getByRole('checkbox', { name: '幹部' }));
    expect(
      dialog().getByRole('checkbox', { name: TEXTS.userForm.requestRequired }).ariaChecked,
    ).toBe('false');
  });

  it('部門を新しく所属させると、一般役職から始まる', async () => {
    await open([user({})], '山田');
    fireEvent.click(dialog().getByRole('checkbox', { name: '模擬店部' }));
    expect(dialog().getAllByRole('checkbox', { name: '幹部' })).toHaveLength(2);
    fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(adminApi.updateUser).toHaveBeenCalledWith(
        2,
        expect.objectContaining({
          roles: [
            {
              departmentId: 1,
              requiresAvailability: true,
              kind: 'general',
              position: null,
              unitId: null,
            },
            {
              departmentId: 2,
              requiresAvailability: true,
              kind: 'general',
              position: null,
              unitId: null,
            },
          ],
        }),
      ),
    );
  });

  it('一覧に、幹部の部門を示す', async () => {
    renderRoute('/admin/people', {
      path: '/admin/people',
      element: <AdminUsers />,
      loaderData: data([
        user({
          roles: [
            {
              departmentId: 1,
              requiresAvailability: true,
              kind: 'manager',
              position: null,
              unitId: null,
            },
          ],
        }),
      ]),
    });
    expect((await screen.findAllByText(/総務部（幹部）/)).length).toBeGreaterThan(0);
  });

  describe('ポジション', () => {
    const manager = (position: string | null) =>
      user({
        roles: [
          { departmentId: 1, requiresAvailability: true, kind: 'manager', position, unitId: null },
        ],
      });

    it('幹部の部門にだけ、入力欄が出る', async () => {
      await open([user({})], '山田');
      expect(dialog().queryByLabelText(TEXTS.userForm.positionIn('総務部'))).toBeNull();
      fireEvent.click(dialog().getByRole('checkbox', { name: '幹部' }));
      expect(dialog().getByLabelText(TEXTS.userForm.positionIn('総務部'))).toBeTruthy();
    });

    it('自由な文字を入れて保存できる', async () => {
      await open([manager(null)], '山田');
      fireEvent.change(dialog().getByLabelText(TEXTS.userForm.positionIn('総務部')), {
        target: { value: '総務部長 兼 会計' },
      });
      fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
      await waitFor(() =>
        expect(adminApi.updateUser).toHaveBeenCalledWith(
          2,
          expect.objectContaining({
            roles: [
              {
                departmentId: 1,
                requiresAvailability: true,
                kind: 'manager',
                position: '総務部長 兼 会計',
                unitId: null,
              },
            ],
          }),
        ),
      );
    });

    it('すでにあるポジションが入力欄に出る。消すと「なし」で保存する', async () => {
      await open([manager('部長')], '山田');
      const input = dialog().getByLabelText<HTMLInputElement>(TEXTS.userForm.positionIn('総務部'));
      expect(input.value).toBe('部長');
      fireEvent.change(input, { target: { value: '' } });
      fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
      await waitFor(() =>
        expect(adminApi.updateUser).toHaveBeenCalledWith(
          2,
          expect.objectContaining({ roles: [expect.objectContaining({ position: null })] }),
        ),
      );
    });

    it('一般役職に戻すと、ポジションは消える', async () => {
      await open([manager('部長')], '山田');
      fireEvent.click(dialog().getByRole('checkbox', { name: '幹部' }));
      fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
      await waitFor(() =>
        expect(adminApi.updateUser).toHaveBeenCalledWith(
          2,
          expect.objectContaining({
            roles: [expect.objectContaining({ kind: 'general', position: null, unitId: null })],
          }),
        ),
      );
    });

    it('一覧に、幹部とポジションを示す', async () => {
      renderRoute('/admin/people', {
        path: '/admin/people',
        element: <AdminUsers />,
        loaderData: data([manager('部長')]),
      });
      expect((await screen.findAllByText(/総務部（幹部・部長）/)).length).toBeGreaterThan(0);
    });
  });
});

describe('課・班', () => {
  beforeEach(() => vi.clearAllMocks());
  const units: Unit[] = [
    { id: 10, departmentId: 1, name: '会計課' },
    { id: 20, departmentId: 2, name: '調理班' },
  ];

  it('課・班のある部門だけ選択欄が出て、その部門の課・班を選んで保存できる', async () => {
    await open([user({})], '山田', units);
    expect(
      dialog().queryByRole('combobox', { name: TEXTS.common.divisionsOf('模擬店部') }),
    ).toBeNull();
    await userEvent.click(
      dialog().getByRole('combobox', { name: TEXTS.common.divisionsOf('総務部') }),
    );
    expect(screen.queryByRole('option', { name: '調理班' })).toBeNull();
    await userEvent.click(await screen.findByRole('option', { name: '会計課' }));
    fireEvent.click(dialog().getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(adminApi.updateUser).toHaveBeenCalledWith(
        2,
        expect.objectContaining({ roles: [expect.objectContaining({ unitId: 10 })] }),
      ),
    );
  });

  it('一覧では「部門/課・班」と表示する', async () => {
    renderRoute('/admin/people', {
      path: '/admin/people',
      element: <AdminUsers />,
      loaderData: data(
        [
          user({
            roles: [
              {
                departmentId: 1,
                requiresAvailability: true,
                kind: 'general',
                position: null,
                unitId: 10,
              },
            ],
          }),
        ],
        units,
      ),
    });
    expect((await screen.findAllByText('総務部/会計課')).length).toBeGreaterThan(0);
  });
});
