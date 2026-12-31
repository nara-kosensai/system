// @vitest-environment jsdom
import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { AdminBuddycomPeriods, type AdminBuddycomPeriodsData } from './AdminBuddycomPeriods';
import { TEXTS } from '@/lib/texts';

const data: AdminBuddycomPeriodsData = {
  periods: {
    global: { opensAt: '2026-10-20T00:00:00Z', closesAt: '2026-11-09T14:59:00Z', state: 'before' },
    departments: [
      {
        departmentId: 1,
        name: '総務部',
        opensAt: null,
        closesAt: null,
        effective: {
          opensAt: '2026-10-20T00:00:00Z',
          closesAt: '2026-11-09T14:59:00Z',
          from: 'global',
          state: 'before',
        },
        target: 1,
        viewed: 1,
      },
      {
        departmentId: 2,
        name: '放送部',
        opensAt: '2026-10-01T00:00:00Z',
        closesAt: '2026-11-01T00:00:00Z',
        effective: {
          opensAt: '2026-10-01T00:00:00Z',
          closesAt: '2026-11-01T00:00:00Z',
          from: 'department',
          state: 'open',
        },
        target: 1,
        viewed: 0,
      },
    ],
  },
};

describe('Buddycom 配布期間', () => {
  it('全体と部門ごとの配布状況・期間・表示済み人数を出す。全体を引き継ぐ部門も分かる', async () => {
    renderRoute('/admin/buddycom/periods', {
      path: '/admin/buddycom/periods',
      element: <AdminBuddycomPeriods />,
      loaderData: data,
    });
    expect(await screen.findByRole('heading', { name: TEXTS.buddycomPeriod.period })).toBeTruthy();
    expect(screen.getByText(TEXTS.buddycomPeriod.distributing)).toBeTruthy(); // 放送部
    expect(screen.getAllByText(TEXTS.buddycomPeriod.notStarted).length).toBe(2); // 全体と総務部（全体を引き継ぐ）
    expect(screen.getByText(TEXTS.buddycomPeriod.viewedCount(0, 1))).toBeTruthy();
    expect(screen.getByText(TEXTS.buddycomPeriod.viewedCount(1, 1))).toBeTruthy();
    expect(screen.getAllByRole('button', { name: TEXTS.common.change })).toHaveLength(3);
    expect(screen.getByRole('tab', { name: TEXTS.buddycomCard.loginInfo })).toBeTruthy();
  });
});
