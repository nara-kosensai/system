// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { md } from '@/lib/datetime';
import type { RequirementTableData } from '@/lib/reviewRequirement';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { ReviewRequirement } from './RequirementTable';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';

const T = TEXTS.dueExtension;
const row = (participationId: string, participationName: string, extendedDueAt?: string) =>
  ({
    submissionId: `s-${participationId}`,
    participationId,
    organizationName: '調理部',
    participationName,
    status: 'draft',
    late: false,
    revisionNumber: null,
    data: {},
    reviewable: false,
    readable: true,
    extendedDueAt,
  }) as const;
const extension = {
  participationId: 'p1',
  organizationName: '調理部',
  participationName: '焼きそば',
  dueAt: '2099-01-10T08:00:00Z',
  reason: '病欠',
  grantedByName: '管理者',
  updatedAt: '2098-12-29T01:00:00Z',
};
const open = (due: RequirementTableData['due']) =>
  renderRoute('/review/requirements/r1', {
    path: '/review/requirements/:requirementId',
    element: <ReviewRequirement />,
    loaderData: {
      edition: null,
      requirement: null,
      rows: [row('p1', '焼きそば', extension.dueAt), row('p2', 'たこ焼き')],
      form: null,
      keys: [],
      cols: [],
      due,
    } satisfies RequirementTableData,
  });

describe('締切の延長（フォームごとの表）', () => {
  beforeEach(() => {
    vi.mocked(v1).mockReset();
  });

  it('管理者でない人には、操作を出さず、延ばした団体の印だけを出す', async () => {
    open(null);
    expect((await screen.findAllByText(T.badge(md(extension.dueAt)))).length).toBeGreaterThan(0);
    expect(screen.queryByText(T.title)).toBeNull();
  });

  it('団体を選び、日本時間の締切と理由を送る。元の締切より前は送れない', async () => {
    vi.mocked(v1).mockResolvedValue(undefined);
    open({ dueAt: '2099-01-01T08:00:00Z', items: [] });
    await userEvent.click(await screen.findByRole('button', { name: T.add }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.type(within(dialog).getByLabelText(T.search), 'たこ');
    expect(within(dialog).queryByText('焼きそば')).toBeNull();
    await userEvent.click(within(dialog).getByRole('checkbox'));
    const save = within(dialog).getByRole('button', { name: T.save });
    const at = within(dialog).getByLabelText(T.dueAt);
    fireEvent.change(at, { target: { value: '2098-12-31T17:00' } });
    expect(within(dialog).getByText(T.invalid)).toBeTruthy();
    expect(save).toHaveProperty('disabled', true);
    fireEvent.change(at, { target: { value: '2099-01-05T17:00' } });
    await userEvent.type(within(dialog).getByLabelText(T.reason), ' 停電 ');
    await userEvent.click(save);
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/requirements/r1/due-extensions', 'PUT', {
        participationIds: ['p2'],
        dueAt: '2099-01-05T08:00:00.000Z',
        reason: '停電',
      }),
    );
  });

  it('延ばした団体を開いて、確かめてから取り消す', async () => {
    vi.mocked(v1).mockResolvedValue(undefined);
    open({ dueAt: '2099-01-01T08:00:00Z', items: [extension] });
    await userEvent.click(await screen.findByRole('button', { name: /病欠/ }));
    await userEvent.click(await screen.findByRole('button', { name: T.cancel }));
    const ask = await screen.findByRole('alertdialog');
    expect(v1).not.toHaveBeenCalled();
    await userEvent.click(within(ask).getByRole('button', { name: T.cancel }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/requirements/r1/due-extensions/p1', 'DELETE'),
    );
  });
});
