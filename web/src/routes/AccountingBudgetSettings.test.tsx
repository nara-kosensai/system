// @vitest-environment jsdom
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { AccountingBudgetSettings } from './AccountingBudgetSettings';

const T = TEXTS.accounting;

const data = (canManage: boolean) => ({
  fiscalYear: { id: 'fy1', name: '2026年度', isCurrent: true },
  budget: {
    sources: [
      { source: 'committee_fee', name: '委員会費', totalYen: 800000, unallocatedYen: 100000, departments: [] },
    ],
    movements: [],
  },
  access: {
    canManage,
    canView: true,
    sources: [{ source: 'committee_fee', name: '委員会費' }],
  },
  requests: null,
});

const render = async (canManage: boolean) => {
  renderRoute('/accounting/budget/settings', {
    path: '/accounting/budget/settings',
    element: <AccountingBudgetSettings />,
    loaderData: data(canManage),
  });
  await screen.findByRole('heading', { name: T.settingsTitle });
};

describe('予算の設定（年度の初めに使う画面）', () => {
  it('会計の担当・管理者には、融通と割当の操作が出る', async () => {
    await render(true);
    expect(screen.getByRole('button', { name: T.transfer })).toBeTruthy();
    expect(screen.getByRole('button', { name: T.editAllocation })).toBeTruthy();
    expect(screen.getByRole('button', { name: T.staffGo })).toBeTruthy();
  });

  it('融通を押すと、融通の入力が出る', async () => {
    await render(true);
    await userEvent.click(screen.getByRole('button', { name: T.transfer }));
    expect(screen.getByRole('form', { name: T.transferLabel })).toBeTruthy();
  });

  it('担当でも管理者でもない人には、操作の代わりに案内だけが出る', async () => {
    await render(false);
    expect(screen.getByText(T.settingsNoPermission)).toBeTruthy();
    expect(screen.queryByRole('button', { name: T.transfer })).toBeNull();
  });
});
