// @vitest-environment jsdom
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { inviteApi } from '@/lib/inviteApi';
import { memberApi, myParticipationApi, roleLabel, rolesFor, type OrgHead } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';
import { OrgMembers, type OrgMembersData } from './Members';

const head: OrgHead = {
  id: 'p1',
  name: '模擬店',
  kind: 'shop',
  status: 'applied',
  organizationId: 'o1',
  organizationName: '団体',
  fiscalYearId: 'y1',
  fiscalYearName: '今年度',
  memberships: [{ id: 'm1', role: 'representative' }],
  advisor: false,
  mine: true,
};
const member = (id: string, displayName: string, role: 'representative' | 'member') => ({
  membershipId: id,
  personId: `person-${id}`,
  displayName,
  email: `${id}@example.test`,
  role,
});

/** 追加のメニューから項目を開く（参加コード・前の年度からの選択は、ダイアログで出る） */
async function openAdd(item: string) {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: TEXTS.orgMembers.addMemberButton }));
  await user.click(await screen.findByRole('menuitem', { name: item }));
}

function show(isAdmin: boolean) {
  const data: OrgMembersData = {
    head,
    members: [
      member('m1', '自分', 'representative'),
      member('m2', 'もう一人の代表', 'representative'),
      member('m3', '構成員', 'member'),
    ],
    requests: [],
    invites: [],
    isAdmin,
  };
  const router = createMemoryRouter([
    {
      path: '/',
      element: (
        <ConfirmProvider>
          <OrgMembers />
        </ConfirmProvider>
      ),
      loader: () => data,
      HydrateFallback: () => null,
    },
  ]);
  render(<RouterProvider router={router} />);
}

describe('代表者の変更は管理者だけ（10-FR-53）', () => {
  it('代表者は、ほかに代表者がいても抜けられず、代表者の役職も変えられない', async () => {
    show(false);
    expect(await screen.findByRole('button', { name: '抜ける' })).toBeDisabled();
    expect(screen.getByText(TEXTS.orgMembers.soleRepresentative)).toBeInTheDocument();
    expect(screen.queryByRole('combobox', { name: 'もう一人の代表の役職' })).toBeNull();
    expect(screen.getAllByRole('button', { name: '外す' })).toHaveLength(1);
    await userEvent.click(screen.getByRole('combobox', { name: '構成員の役職' }));
    const list = await screen.findByRole('listbox');
    expect(within(list).queryByRole('option', { name: '代表者' })).toBeNull();
  });

  it('管理者は代表者を変えられる', async () => {
    show(true);
    expect(await screen.findByRole('button', { name: '抜ける' })).toBeEnabled();
    expect(screen.getAllByRole('button', { name: '外す' })).toHaveLength(2);
    await userEvent.click(screen.getByRole('combobox', { name: '構成員の役職' }));
    expect(await screen.findByRole('option', { name: '代表者' })).toBeInTheDocument();
  });
});

describe('団体の招待コード（10-FR-51）', () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  const T = TEXTS.orgInvite;

  it('代表者が役割を選んで発行し、使えなくできる。代表者のコードは選べない', async () => {
    const link = {
      id: 'l1',
      affiliation: 'student' as const,
      participationId: 'p1',
      role: 'cook',
      createdAt: '2026-12-29T00:00:00Z',
      expiresAt: '2027-01-12T00:00:00Z',
      uses: 0,
      status: 'active' as const,
      users: [],
    };
    const create = vi.spyOn(inviteApi, 'create').mockResolvedValue({ ...link, code: 'ABCD2345' });
    const revoke = vi.spyOn(inviteApi, 'revoke').mockResolvedValue(undefined);
    show(false);
    await openAdd(TEXTS.orgMembers.addByCodeItem);
    await userEvent.click(await screen.findByRole('combobox', { name: T.role }));
    const list = within(await screen.findByRole('listbox'));
    expect(list.queryByRole('option', { name: '代表者' })).toBeNull();
    // 模擬店に出演者は出ない（10-FR-81）
    expect(list.queryByRole('option', { name: roleLabel('performer') })).toBeNull();
    await userEvent.click(list.getByRole('option', { name: roleLabel('cook') }));
    await userEvent.click(screen.getByRole('button', { name: T.issue }));
    expect(await screen.findByText('ABCD2345')).toBeInTheDocument();
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({ affiliation: 'student', participationId: 'p1', role: 'cook' }),
    );
    const row = within(screen.getByRole('list', { name: T.listLabel }));
    expect(row.getByRole('button', { name: T.copyCode('ABCD2345') })).toBeInTheDocument();
    expect(row.getByText(T.uses(0))).toBeInTheDocument();
    await userEvent.click(row.getByRole('button', { name: T.revoke }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: T.revoke }),
    );
    await waitFor(() => expect(revoke).toHaveBeenCalledWith('l1'));
    await waitFor(() => expect(screen.queryByText('ABCD2345')).toBeNull());
  });
});

it('使える役職は参加の種類で決まる（10-FR-81）', () => {
  expect(rolesFor('stage')).toEqual(['representative', 'performer', 'member']);
  expect(rolesFor('exhibit')).toEqual(['representative', 'member']);
  expect(rolesFor('shop')).not.toContain('performer');
});

describe('ユーザーを検索して追加（10-FR-72）', () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  const T = TEXTS.memberSearch;

  it('名字だけを出し、選んだ役職で追加する。登録済みの人には追加を出さない', async () => {
    const search = vi.spyOn(memberApi, 'search').mockResolvedValue([
      { personId: 'a', surname: '山田', alreadyMember: false },
      { personId: 'b', surname: '山本', alreadyMember: true },
    ]);
    const add = vi.spyOn(memberApi, 'add').mockResolvedValue({ id: 'm9' });
    show(false);
    await openAdd(TEXTS.orgMembers.addFromPrevItem);
    await userEvent.type(await screen.findByRole('searchbox', { name: T.query }), '山');
    await userEvent.click(screen.getByRole('button', { name: T.search }));
    const list = within(await screen.findByRole('list', { name: T.results }));
    expect(search).toHaveBeenCalledWith('p1', '山');
    expect(list.queryByRole('button', { name: T.addAria('山本') })).toBeNull();
    await userEvent.click(list.getByRole('button', { name: T.addAria('山田') }));
    await waitFor(() => expect(add).toHaveBeenCalledWith('p1', 'a', 'member'));
    await waitFor(() => expect(list.getAllByText(T.already)).toHaveLength(2));
  });
});

function showDelete(members: OrgMembersData['members']) {
  const data: OrgMembersData = { head, members, requests: [], invites: [], isAdmin: false };
  const router = createMemoryRouter([
    {
      path: '/',
      element: (
        <ConfirmProvider>
          <OrgMembers />
        </ConfirmProvider>
      ),
      loader: () => data,
      HydrateFallback: () => null,
    },
  ]);
  render(<RouterProvider router={router} />);
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('団体の削除は代表者だけ・構成員がいないとき（10-FR-79）', () => {
  it('ほかの構成員がいれば、削除のボタンは無効で理由を出す', async () => {
    showDelete([member('m1', '自分', 'representative'), member('m3', '構成員', 'member')]);
    expect(await screen.findByRole('button', { name: TEXTS.orgDelete.button })).toBeDisabled();
    expect(screen.getByText(TEXTS.orgDelete.othersRemain)).toBeInTheDocument();
  });

  it('構成員がいなければ、確認のあと削除を呼ぶ', async () => {
    const remove = vi.spyOn(myParticipationApi, 'remove').mockResolvedValue(undefined);
    showDelete([member('m1', '自分', 'representative')]);
    const button = await screen.findByRole('button', { name: TEXTS.orgDelete.button });
    expect(button).toBeEnabled();
    await userEvent.click(button);
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.orgDelete.confirmLabel }),
    );
    expect(remove).toHaveBeenCalledWith('p1');
  });
});
