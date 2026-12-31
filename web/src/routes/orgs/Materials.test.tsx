// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import type { ParticipationMaterial, ParticipationMaterials } from '@/lib/materials';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { OrgMaterials } from './Materials';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';

const T = TEXTS.materials;
const material = (over: Partial<ParticipationMaterial> = {}): ParticipationMaterial => ({
  id: 'm1',
  title: '衛生の手引き',
  description: '',
  version: 2,
  file: { id: 'f1', name: 'eisei.pdf', kind: 'pdf', size: 2048 },
  updatedAt: '2026-12-29T01:00:00Z',
  askConfirm: true,
  ...over,
});
const open = (d: ParticipationMaterials) =>
  renderRoute('/orgs/p1/materials', {
    path: '/orgs/:participationId/materials',
    element: <OrgMaterials />,
    loaderData: d,
  });

describe('団体の資料（SPEC-25）', () => {
  beforeEach(() => {
    vi.mocked(v1).mockReset();
  });

  it('代表者は、見ている版を確認できる', async () => {
    vi.mocked(v1).mockResolvedValue(undefined);
    open({ items: [material()], canConfirm: true });
    await userEvent.click(await screen.findByRole('button', { name: T.confirm }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/participations/p1/materials/m1/confirm', 'POST', {
        version: 2,
      }),
    );
  });

  it('読んでいる間に差し替わったら、その旨を出す', async () => {
    vi.mocked(v1).mockImplementation(() =>
      Promise.reject(new ProblemError('x', 409, 'material-replaced')),
    );
    open({ items: [material()], canConfirm: true });
    await userEvent.click(await screen.findByRole('button', { name: T.confirm }));
    expect(await screen.findByText(T.replacedWhileReading)).toBeInTheDocument();
  });

  it('代表者でない人・確認済み・確認を求めない資料には、確認のボタンを出さない', async () => {
    const { unmount } = open({ items: [material()], canConfirm: false });
    expect(await screen.findByText(T.unconfirmed)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: T.confirm })).toBeNull();
    unmount();
    open({
      items: [
        material({ confirmedAt: '2026-12-29T02:00:00Z' }),
        material({ id: 'm2', title: '搬入図', askConfirm: false }),
      ],
      canConfirm: true,
    });
    const cards = (await screen.findAllByRole('heading', { level: 2 })).map((h) =>
      h.closest('li')!,
    );
    expect(within(cards[0]!).getByText(T.confirmed)).toBeInTheDocument();
    expect(within(cards[1]!).queryByText(T.unconfirmed)).toBeNull();
    expect(screen.queryByRole('button', { name: T.confirm })).toBeNull();
  });
});
