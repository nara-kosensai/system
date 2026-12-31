// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminFiscalYear, Requirement } from '@/lib/documentsAdmin';
import { renderRoute } from '@/test/renderRoute';
import { AdminForms, type AdminFormsData } from './AdminForms';

vi.mock('@/lib/documentsAdmin', async (orig) => {
  const actual = await orig<typeof import('@/lib/documentsAdmin')>();
  return {
    ...actual,
    requirementApi: {
      ...actual.requirementApi,
      list: vi.fn(),
      copy: vi.fn(),
    },
  };
});
import { requirementApi } from '@/lib/documentsAdmin';
import { TEXTS } from '@/lib/texts';

const years: AdminFiscalYear[] = [
  {
    id: 'y1',
    number: 2025,
    name: '2025年度',
    status: 'closed',
    isCurrent: false,
    days: ['2025-12-06'],
  },
  {
    id: 'y2',
    number: 2026,
    name: '2026年度',
    status: 'prep',
    isCurrent: true,
    days: ['2026-12-05'],
  },
];

const req = (over: Partial<Requirement>): Requirement => ({
  id: 'r1',
  fiscalYearId: 'y2',
  name: '販売届',
  formVersionId: 'v1',
  formName: '販売届様式',
  formVersionNumber: 1,
  required: true,
  status: 'draft',
  latePolicy: 'reject',
  ...over,
});

const data = (requirements: Requirement[]): AdminFormsData => ({
  years,
  edition: years[1]!,
  requirements,
});

const renderList = (loader: AdminFormsData) =>
  renderRoute(
    '/admin/forms?edition=y2',
    {
      path: '/admin/forms',
      element: <AdminForms />,
      loaderData: loader,
    },
    [{ path: '/admin/forms/:requirementId', element: <p>フォームの詳細</p> }],
  );

describe('フォームの一覧（SPEC-11 11-FR-10・12）', () => {
  beforeEach(() => vi.clearAllMocks());

  it('年度のフォームを、対象・回答の単位・状態つきで出す', async () => {
    renderList(
      data([
        req({ id: 'r1' }),
        req({
          id: 'r2',
          name: '電力使用願',
          status: 'published',
          targetKinds: ['shop', 'exhibit'],
          required: false,
        }),
      ]),
    );
    const row = (await screen.findByText('電力使用願')).closest('tr')!;
    expect(row.textContent).toContain('模擬店・展示');
    expect(row.textContent).toContain('団体ごとに1つ');
    expect(row.textContent).toContain('任意');
    expect(row.textContent).toContain('公開済み');
    expect(screen.getAllByRole('link', { name: TEXTS.common.open })[0]).toHaveAttribute(
      'href',
      '/admin/forms/r1?edition=y2',
    );
    expect(within(row).getByRole('link', { name: TEXTS.adminForm.aggregate })).toHaveAttribute(
      'href',
      '/admin/forms/r2/results',
    );
    expect(screen.getByRole('link', { name: TEXTS.common.create })).toHaveAttribute(
      'href',
      '/admin/forms/new?edition=y2',
    );
  });

  it('年度にフォームがなければ空の文を出す', async () => {
    renderList(data([]));
    expect(await screen.findByText(TEXTS.adminForms.noForms)).toBeTruthy();
  });

  it('前の年度のフォームを、日付をずらして下書きで複製し、複製したフォームへ移る', async () => {
    vi.mocked(requirementApi.list).mockResolvedValue([req({ id: 'old', name: '昨年の販売届' })]);
    vi.mocked(requirementApi.copy).mockResolvedValue({ id: 'new1' });
    const { router } = renderList(data([]));
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.adminForms.duplicateFromPrev }),
    );
    const dialog = await screen.findByRole('dialog', { name: TEXTS.adminForms.duplicateFromPrev });
    await waitFor(() => expect(requirementApi.list).toHaveBeenCalledWith('y1'));
    expect(within(dialog).getByLabelText(TEXTS.adminForms.shiftDays)).toHaveValue(364);
    await userEvent.click(
      await within(dialog).findByRole('button', { name: TEXTS.common.duplicate }),
    );
    await waitFor(() => expect(requirementApi.copy).toHaveBeenCalledWith('old', 'y2', 364));
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/forms/new1'));
  });
});
