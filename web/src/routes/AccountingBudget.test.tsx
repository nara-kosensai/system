// @vitest-environment jsdom
import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { AccountingBudget } from './AccountingBudget';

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
  requests: { departments: [], items: [] },
});

const render = async (canManage: boolean) => {
  renderRoute('/accounting/budget', {
    path: '/accounting/budget',
    element: <AccountingBudget />,
    loaderData: data(canManage),
  });
  await screen.findByRole('heading', { name: T.title });
};

describe('予算の画面（年度の作業から設定と決算を開く）', () => {
  it('担当でも管理者でもない人には、年度の作業は出ない', async () => {
    await render(false);
    expect(screen.queryByText(T.yearWork)).toBeNull();
    expect(screen.getByRole('button', { name: T.requestNew })).toBeTruthy();
  });

  it('会計の担当・管理者には、上に「予算の設定」のボタンは出ず、年度の作業から開ける', async () => {
    await render(true);
    expect(screen.queryByRole('button', { name: T.settingsOpen })).toBeNull();
    expect(screen.getByText(T.yearWork)).toBeTruthy();
    expect(screen.getByRole('button', { name: new RegExp(T.settingsOpen) })).toBeTruthy();
    expect(screen.getByRole('button', { name: new RegExp(TEXTS.accounting.clTitle) })).toBeTruthy();
  });
});
