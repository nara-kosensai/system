// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '@/test/renderRoute';
import type { DualRequest, RetentionExtension } from '@/lib/adminPeople';
import { AdminApprovals } from './AdminApprovals';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(() => Promise.resolve(undefined)),
}));
import { v1 } from '@/lib/auth';

const ME = '11111111-1111-1111-1111-111111111111';
const OTHER = '22222222-2222-2222-2222-222222222222';

const dual: DualRequest[] = [
  {
    id: 'd1',
    action: 'people.merge',
    keep: 'aaaaaaaa-0000-0000-0000-000000000000',
    drop: 'bbbbbbbb-0000-0000-0000-000000000000',
    keepName: '山田 太郎',
    keepEmail: 'yamada1@example.com',
    dropName: '山田 太郎',
    dropEmail: 'yamada2@example.com',
    status: 'pending',
    requestedBy: OTHER,
    requestedAt: '2026-12-24T01:00:00Z',
  },
  {
    id: 'd2',
    action: 'buddycom.emergency_csv',
    note: '同期が止まったため',
    status: 'pending',
    requestedBy: ME,
    requestedAt: '2026-12-24T02:00:00Z',
  },
];

const retention: RetentionExtension[] = [
  {
    id: 'r1',
    fiscalYearId: 'y2',
    until: '2028-03-31',
    reason: '監査のため',
    status: 'pending',
    requestedBy: OTHER,
    requestedAt: '2026-12-24T03:00:00Z',
  },
];

const open = async (items = dual) => {
  const r = renderRoute('/admin/approvals', {
    path: '/admin/approvals',
    element: <AdminApprovals />,
    loaderData: { dual: items, retention, meId: ME },
  });
  await screen.findAllByRole('button', { name: TEXTS.common.approve });
  return r;
};

describe('承認待ち（二者承認・保存期限の延長）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(v1).mockResolvedValue(undefined);
  });

  it('自分が申請したものには承認・却下のボタンを出さない', async () => {
    await open();
    // 承認・却下は、他の人の申請（人の統合1件と延長1件）だけに出る
    expect(screen.getAllByRole('button', { name: TEXTS.common.approve })).toHaveLength(2);
    expect(screen.getAllByRole('button', { name: TEXTS.common.reject })).toHaveLength(2);
    expect(screen.getAllByText(TEXTS.approvals.ownRequest)).toHaveLength(1);
  });

  it('残っている人の統合の申請は、申請した本人も承認できる', async () => {
    await open([{ ...(dual[0] as DualRequest), requestedBy: ME }]);
    expect(screen.getAllByRole('button', { name: TEXTS.common.approve })).toHaveLength(2);
    expect(screen.queryByText(TEXTS.approvals.ownRequest)).toBeNull();
  });

  it('承認すると、確認のあとで承認の API を呼ぶ', async () => {
    await open();
    fireEvent.click(
      screen.getAllByRole('button', { name: TEXTS.common.approve })[0] as HTMLElement,
    );
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.approve }));
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/admin/dual-control/d1/approve', 'POST'));
  });

  it('人の統合は、同じ名前でもメールで見分けられる', async () => {
    await open();
    expect(screen.getAllByText(/yamada1@example.com/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/yamada2@example.com/).length).toBeGreaterThan(0);
  });

  it('保存期限の延長を承認できる', async () => {
    await open();
    fireEvent.click(
      screen.getAllByRole('button', { name: TEXTS.common.approve })[1] as HTMLElement,
    );
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.approve }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/admin/retention/extensions/r1/approve', 'POST'),
    );
  });
});
