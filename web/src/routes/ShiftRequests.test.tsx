// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoardData, InputStatus } from '../api';
import { renderRoute } from '../test/renderRoute';
import { at, setupData, slots, user, users } from './shiftsetup/fixtures';
import { ShiftRequests } from './ShiftRequests';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  remindAvailability: vi.fn(),
}));
import { remindAvailability } from '../api';
import { TEXTS } from '@/lib/texts';

const more = [...users, user(103, '高橋', 1), user(104, '田中', 1), user(105, '伊藤', 1)];
const status = more.map((u): InputStatus => ({
  userId: u.id,
  name: u.name,
  email: u.email,
  required: true,
  submittedAt: u.id === 100 || u.id === 103 ? '2026-10-05T00:00:00.000Z' : null,
  entryCount: 0,
}));
const board = {
  assignments: [],
  published: [],
  // 高橋は 11 時からの枠に入れない
  availabilities: [
    {
      userId: 103,
      type: 'ng',
      departmentId: null,
      start: Date.parse(at('2026-11-07', '11:00')),
      end: Date.parse(at('2026-11-07', '13:00')),
    },
  ],
  excludedSlotIds: [3],
  versions: {},
  unconfirmed: [],
} as unknown as BoardData;

const open = (path = '/admin/shifts/requests') =>
  renderRoute(path, {
    path: '/admin/shifts/requests',
    element: <ShiftRequests />,
    loaderData: { ...setupData, slots, users: more, status, board },
  });

beforeEach(() => {
  localStorage.clear();
  vi.mocked(remindAvailability).mockReset().mockResolvedValue({ sent: 2 });
});

describe('希望の状況', () => {
  it('自分の部門の提出人数と、まだの人を出す', async () => {
    open();
    expect(await screen.findByText('2 / 4人')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /田中/ })).toHaveAttribute(
      'href',
      '/admin/people/104?tab=availability',
    );
    expect(screen.queryByRole('link', { name: /山田/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('tab', { name: TEXTS.shiftRequests.submittedTab(2) }));
    expect(await screen.findByRole('link', { name: /山田/ })).toBeInTheDocument();
  });

  it('入れる人数が必要な人数の2倍以下の枠を、色だけでなく文字でも示す', async () => {
    open();
    const row = (await screen.findByText('11/7(土) 11:00–13:00')).closest('li')!;
    // 4人のうち1人が入れない。まだの2人は入れると数え、その数を添える
    expect(row).toHaveTextContent('入れる 3人 / 必要 3人（未提出 2）');
    expect(row).toHaveTextContent(TEXTS.shiftRequests.fewer);
    // 対象日でない枠は数えない
    expect(screen.queryByText('11/9(月) 09:00–10:00')).not.toBeInTheDocument();
  });

  it('確認のあと、選んでいる部門のまだの人へまとめて知らせる', async () => {
    open();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.shiftRequests.notifyTogether }),
    );
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(TEXTS.shiftRequests.remindTitle(2));
    expect(remindAvailability).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.notifications }));
    await waitFor(() => expect(remindAvailability).toHaveBeenCalledWith(1));
  });

  it('すべての部門なら、部門を絞らずに知らせる', async () => {
    open('/admin/shifts/requests?dept=all');
    expect(await screen.findByText('2 / 6人')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: TEXTS.shiftRequests.notifyTogether }));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.notifications }));
    await waitFor(() => expect(remindAvailability).toHaveBeenCalledWith(null));
  });
});
