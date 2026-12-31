// @vitest-environment jsdom
import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { AvailabilityData } from '../api';
import { renderRoute } from '../test/renderRoute';
import { Shifts, type ShiftsData } from './Shifts';

const at = (h: number) => new Date(2026, 9, 10, h).toISOString();
const availability = (over: Partial<AvailabilityData>): AvailabilityData => ({
  period: { opensAt: null, closesAt: null },
  open: true,
  days: ['2026-10-10'],
  departments: [
    { id: 1, name: '総務部', open: true, opensAt: null, closesAt: null, days: ['2026-10-10'] },
  ],
  slots: [{ departmentId: 1, startsAt: at(9), endsAt: at(10) }],
  submittedAt: null,
  entries: [],
  ...over,
});

const data = (a: AvailabilityData): ShiftsData => ({
  availability: a,
  shifts: {
    publishedAt: null,
    shifts: [
      {
        slotId: 1,
        startsAt: '2099-11-01T00:00:00.000Z',
        endsAt: '2099-11-01T01:00:00.000Z',
        department: '総務部',
        postId: 5,
        post: '受付',
      },
    ],
  },
  markedPosts: [5],
});
const show = (a: AvailabilityData, url = '/staff/shifts') =>
  renderRoute(url, { path: '/staff/shifts/:tab?', element: <Shifts />, loaderData: data(a) });

describe('シフト画面', () => {
  it('受付中で未提出なら、希望の入力を先に開く', async () => {
    show(availability({}));
    const tab = await screen.findByRole('tab', { name: '希望' });
    expect(tab.getAttribute('aria-selected')).toBe('true');
  });

  it('提出済みなら、確定したシフトを先に開く。次のシフトからマップを開ける', async () => {
    show(availability({ submittedAt: '2099-10-01T00:00:00.000Z' }));
    const tab = await screen.findByRole('tab', { name: 'シフト' });
    expect(tab.getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('link', { name: 'マップ' }).getAttribute('href')).toBe(
      '/staff/map?post=5',
    );
  });

  it('URL で開くタブを決められる', async () => {
    show(availability({ submittedAt: '2099-10-01T00:00:00.000Z' }), '/staff/shifts/requests');
    const tab = await screen.findByRole('tab', { name: '希望' });
    expect(tab.getAttribute('aria-selected')).toBe('true');
  });
});
