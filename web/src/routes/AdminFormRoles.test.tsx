// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  AdminFiscalYear,
  PersonHit,
  ReviewerRole,
  RoleAssignmentList,
} from '@/lib/documentsAdmin';
import { renderRoute } from '@/test/renderRoute';
import { AdminFormRoles, type AdminFormRolesData } from './AdminFormRoles';

vi.mock('@/lib/documentsAdmin', async (orig) => {
  const actual = await orig<typeof import('@/lib/documentsAdmin')>();
  return {
    ...actual,
    roleApi: { ...actual.roleApi, set: vi.fn() },
    personApi: { ...actual.personApi, search: vi.fn() },
    reviewerRoleApi: {
      ...actual.reviewerRoleApi,
      create: vi.fn(),
      rename: vi.fn(),
      remove: vi.fn(),
    },
  };
});
import { personApi, reviewerRoleApi, roleApi } from '@/lib/documentsAdmin';

const years: AdminFiscalYear[] = [
  { id: 'y2', number: 2026, name: '2026年度', status: 'prep', isCurrent: true, days: [] },
];

const person = (id: string, displayName: string, email: string): PersonHit => ({
  id,
  displayName,
  email,
  affiliation: 'teacher',
});

const list = (people: PersonHit[]): RoleAssignmentList => ({
  personIds: people.map((p) => p.id),
  people,
});

/** 決まった担当（主事・担当教員）と、作った担当（模擬店・展示。展示は段で使用中） */
const reviewerRoles = (): ReviewerRole[] => [
  { key: 'officer', name: '主事・主事補', builtin: true, assignable: true, inUse: false },
  {
    key: 'supervising_teacher',
    name: '担当教員',
    builtin: true,
    assignable: false,
    inUse: false,
  },
  { key: 'shop-staff', name: '模擬店担当者', builtin: false, assignable: true, inUse: false },
  { key: 'exhibit-staff', name: '展示担当者', builtin: false, assignable: true, inUse: true },
];

const data = (): AdminFormRolesData => ({
  years,
  edition: years[0]!,
  reviewerRoles: reviewerRoles(),
  assignments: {
    officer: list([]),
    'shop-staff': list([person('p1', '山田 太郎', 'yamada@example.test')]),
    'exhibit-staff': list([]),
  },
});

const renderRoles = () =>
  renderRoute('/admin/forms/roles?edition=y2', {
    path: '/admin/forms/roles',
    element: <AdminFormRoles />,
    loaderData: data(),
  });

describe('審査の担当者（11-FR-11・33）', () => {
  beforeEach(() => vi.clearAllMocks());

  it('作った担当と決まった担当を出し、担当教員は団体設定から追加すると書く', async () => {
    renderRoles();
    const shop = within(
      await screen.findByLabelText(TEXTS.adminFormRoles.assigneesOf('模擬店担当者')),
    );
    expect(shop.getByText('山田 太郎')).toBeTruthy();
    expect(
      screen.getByText(TEXTS.adminFormRoles.advisorBefore, { exact: false }),
    ).toHaveTextContent(
      `${TEXTS.adminFormRoles.advisorBefore}${TEXTS.adminFormRoles.orgSettings}${TEXTS.adminFormRoles.advisorAfter}`,
    );
    expect(
      screen.getByRole('link', { name: TEXTS.adminFormRoles.orgSettings }).getAttribute('href'),
    ).toMatch(/^\/admin\/participations\?edition=/);
    // 担当教員のカードは出さない（人を割り当てられるものだけ）
    expect(screen.queryByText(TEXTS.adminFormRoles.assigneesOf('担当教員'))).toBeNull();
    expect(screen.getAllByText(TEXTS.adminFormRoles.noAssignee)).toHaveLength(2);
  });

  it('担当を作成で名前を入れると、作る', async () => {
    vi.mocked(reviewerRoleApi.create).mockResolvedValue({
      key: 'new',
      name: '模擬店担当者',
      builtin: false,
      assignable: true,
      inUse: false,
    });
    renderRoles();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.adminFormRoles.createAssignee }),
    );
    const dialog = await screen.findByRole('dialog', { name: TEXTS.adminFormRoles.createAssignee });
    await userEvent.type(within(dialog).getByLabelText(TEXTS.common.name), '  模擬店担当者  ');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(reviewerRoleApi.create).toHaveBeenCalledWith('模擬店担当者'));
  });

  it('決まった担当には名前の変更と消すを出さず、段で使っている担当は消せない', async () => {
    renderRoles();
    await screen.findByLabelText(TEXTS.adminFormRoles.assigneesOf('模擬店担当者'));
    // 作った担当（二つ）だけ名前を変えられる
    expect(
      screen.getAllByRole('button', { name: TEXTS.adminFormRoles.renameAssignee }),
    ).toHaveLength(2);
    expect(
      screen.getByRole('button', { name: TEXTS.adminFormRoles.eraseRole('展示担当者') }),
    ).toHaveProperty('disabled', true);
    expect(screen.getByText(TEXTS.adminForm.roleInUse)).toBeTruthy();
    // 主事の行に消すはない（決まったもの）
    const [erase = ''] = TEXTS.adminFormRoles.eraseRole('\0').split('\0');
    expect(screen.getAllByRole('button', { name: (name) => name.startsWith(erase) })).toHaveLength(
      2,
    );
  });

  it('消すは確かめてから行う', async () => {
    vi.mocked(reviewerRoleApi.remove).mockResolvedValue(undefined);
    renderRoles();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.adminFormRoles.eraseRole('模擬店担当者') }),
    );
    const confirm = await screen.findByRole('alertdialog');
    await userEvent.click(within(confirm).getByRole('button', { name: TEXTS.common.erase }));
    await waitFor(() => expect(reviewerRoleApi.remove).toHaveBeenCalledWith('shop-staff'));
  });

  it('人を探して選び、保存すると担当の人を全部置き換える', async () => {
    vi.mocked(personApi.search).mockResolvedValue([person('p2', '佐藤 花子', 'sato@example.test')]);
    vi.mocked(roleApi.set).mockResolvedValue(undefined);
    renderRoles();
    await userEvent.click(
      (await screen.findAllByRole('button', { name: TEXTS.adminFormRoles.changeAssignee }))[1]!,
    );
    const dialog = await screen.findByRole('dialog', {
      name: TEXTS.adminFormRoles.assigneesOf('模擬店担当者'),
    });
    const search = within(dialog).getByRole('combobox', { name: TEXTS.common.findPerson });
    await userEvent.type(search, '佐藤');
    await waitFor(() => expect(personApi.search).toHaveBeenCalledWith('佐藤'));
    await userEvent.click(await screen.findByRole('option', { name: /佐藤 花子/ }));
    const picked = within(dialog).getByLabelText(TEXTS.adminFormRoles.selectedAssignee);
    expect(within(picked).getByText('山田 太郎')).toBeTruthy();
    expect(within(picked).getByText('佐藤 花子')).toBeTruthy();

    // 山田さんを外してから保存
    await userEvent.click(
      within(picked).getByRole('button', { name: TEXTS.adminFormRoles.removePerson('山田 太郎') }),
    );
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(roleApi.set).toHaveBeenCalledWith('y2', 'shop-staff', ['p2']));
  });
});
