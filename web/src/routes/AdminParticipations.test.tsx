// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '@/test/renderRoute';
import { AdminParticipations } from './AdminParticipations';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(() => Promise.resolve({ id: 'new' })),
}));
import { v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

const years = [
  { id: 'y2', number: 2, name: '2026年度', status: 'prep', isCurrent: true, days: [] },
];
const participations = [
  {
    id: 'p1',
    organizationId: 'o1',
    organizationName: '3年1組',
    kind: 'shop',
    name: '焼きそば',
    status: 'preparing',
    location: '',
    memberCount: 4,
    advisorCount: 1,
    version: 1,
  },
];
const organizations = [{ id: 'o1', name: '3年1組', kind: 'class' }];

const open = () =>
  renderRoute('/admin/participations', {
    path: '/admin/participations',
    element: <AdminParticipations />,
    loaderData: { years, edition: years[0], participations, organizations },
  });

describe('管理の団体（SPEC-10 10-FR-20・21）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(v1).mockResolvedValue({ id: 'new' });
  });

  it('年度の団体を一覧に出し、概要へ行ける', async () => {
    open();
    expect(await screen.findByText('焼きそば')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: TEXTS.common.open })).toHaveAttribute(
      'href',
      '/orgs/p1',
    );
    expect(screen.getByText('4人')).toBeInTheDocument();
  });

  it('団体を新しく作ってから、年度に登録する', async () => {
    open();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.register }));
    const dialog = within(await screen.findByRole('dialog'));
    fireEvent.change(await dialog.findByLabelText('団体'), { target: { value: '' } });
    fireEvent.change(screen.getByLabelText('団体の名前'), { target: { value: ' 写真部 ' } });
    fireEvent.change(screen.getByLabelText('店名・企画名'), { target: { value: '写真展' } });
    fireEvent.change(screen.getByLabelText('参加の種類'), { target: { value: 'exhibit' } });
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.register }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/participations', 'POST', {
        organizationId: 'new',
        fiscalYearId: 'y2',
        kind: 'exhibit',
        name: '写真展',
      }),
    );
    expect(v1).toHaveBeenCalledWith('/organizations', 'POST', { name: '写真部', kind: 'class' });
  });

  it('状態は、今の状態から進める先だけ選べる。停止は理由を入れてから送る', async () => {
    open();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.status }));
    const dialog = within(await screen.findByRole('dialog'));
    fireEvent.change(dialog.getByLabelText(TEXTS.adminParticipations.nextStatus), {
      target: { value: 'suspended' },
    });
    const send = dialog.getByRole('button', { name: TEXTS.adminParticipations.change });
    expect(send).toBeDisabled();
    fireEvent.change(dialog.getByLabelText(TEXTS.common.reason), {
      target: { value: '衛生の指摘' },
    });
    fireEvent.click(send);
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/participations/p1/status', 'POST', {
        status: 'suspended',
        reason: '衛生の指摘',
      }),
    );
  });

  it('前の年度があれば、ヘッダーに「前の年度から複製」を出す', async () => {
    const prev = {
      id: 'y1',
      number: 1,
      name: '2025年度',
      status: 'closed',
      isCurrent: false,
      days: [],
    };
    renderRoute('/admin/participations', {
      path: '/admin/participations',
      element: <AdminParticipations />,
      loaderData: {
        years: [years[0], prev],
        edition: years[0],
        participations,
        organizations,
      },
    });
    expect(
      await screen.findByRole('button', { name: TEXTS.adminForms.duplicateFromPrev }),
    ).toBeInTheDocument();
  });
});
