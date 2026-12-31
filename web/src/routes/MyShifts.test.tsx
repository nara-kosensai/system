// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { MyShifts as MyShiftsData } from '../api';
import { renderRoute } from '../test/renderRoute';
import { MyShifts } from './MyShifts';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  ackShiftChanges: vi.fn(() => Promise.resolve()),
}));
import { ackShiftChanges } from '../api';
import { TEXTS } from '@/lib/texts';

const at = (h: number) => new Date(2099, 10, 1, h).toISOString();
const before = { postId: 5, post: '受付', startsAt: at(9), endsAt: at(10) };
const after = { postId: 6, post: '校門', startsAt: at(13), endsAt: at(15) };
const show = (data: Partial<MyShiftsData>) =>
  renderRoute('/x', {
    path: '/x',
    element: <MyShifts />,
    loaderData: {
      shifts: [{ slotId: 1, department: '総務部', ...after }],
      publishedAt: null,
      markedPosts: [6],
      ...data,
    },
  });

describe('自分のシフト', () => {
  it('次のシフトを先に出し、マップを開ける', async () => {
    show({});
    const next = within(await screen.findByRole('region', { name: TEXTS.common.nextShift }));
    expect(next.getByText('13:00–15:00')).toBeTruthy();
    expect(next.getByRole('link', { name: 'マップ' }).getAttribute('href')).toBe(
      '/staff/map?post=6',
    );
    expect(screen.queryByRole('region', { name: TEXTS.myShifts.changeShift })).toBeNull();
  });

  it('変わった予定は、確認するまで前と後を出す', async () => {
    show({
      changes: [
        { id: 3, before, after },
        { id: 4, before },
      ],
    });
    const changes = within(await screen.findByRole('region', { name: TEXTS.myShifts.changeShift }));
    expect(
      changes.getByText(
        (t) => t.startsWith(`${TEXTS.myShifts.after}：`) && t.endsWith('13:00–15:00 校門'),
      ),
    ).toBeTruthy();
    expect(changes.getByText((t) => t.startsWith(`${TEXTS.myShifts.cancelled}：`))).toBeTruthy();
    fireEvent.click(changes.getByRole('button', { name: TEXTS.common.confirm }));
    expect(ackShiftChanges).toHaveBeenCalledWith([3, 4]);
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: TEXTS.myShifts.changeShift })).toBeNull(),
    );
  });
});
