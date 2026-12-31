// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { EditionDetailData } from '@/lib/editionSettings';
import { renderRoute } from '@/test/renderRoute';
import { AdminEditionDetail } from './AdminEditionDetail';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(() => Promise.resolve(undefined)),
}));
import { v1 } from '@/lib/auth';

const data: EditionDetailData = {
  edition: {
    id: 'y2',
    number: 2026,
    name: '2026年度',
    status: 'prep',
    isCurrent: true,
    days: ['2026-12-05', '2026-12-06'],
    prepFrom: '2026-12-01',
    applicationDeadline: null,
  },
  years: [
    { id: 'y1', number: 2025, name: '2025年度', status: 'closed', isCurrent: false, days: [] },
    { id: 'y2', number: 2026, name: '2026年度', status: 'prep', isCurrent: true, days: [] },
    { id: 'y3', number: 2027, name: '2027年度', status: 'prep', isCurrent: false, days: [] },
  ],
  exceptions: [],
  range: { from: '2026-12-01', to: '2026-12-07' },
  holidays: [{ day: '2026-12-05', isHoliday: true, note: '振替休日' }],
  headcount: { exhibit: [], shop: [{ role: 'cook', min: 2, max: 0 }], stage: [] },
  extras: {
    exhibit: { schema: {}, uiSchema: {} },
    shop: { schema: {}, uiSchema: {} },
    stage: { schema: {}, uiSchema: {} },
  },
};

const open = (d: EditionDetailData = data) =>
  renderRoute('/admin/editions/y2', {
    path: '/admin/editions/:editionId',
    element: <AdminEditionDetail />,
    loaderData: d,
  });

describe('年度の詳細（SPEC-10 10-FR-01・10・33・45・47・49・04、SPEC-12 12-FR-22）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(v1).mockResolvedValue(undefined);
  });

  it('休業日を表示し、範囲の外の日は選べないようにする', async () => {
    open();
    expect(await screen.findByText('2026/12/5')).toBeInTheDocument();
    expect(screen.getByText('振替休日')).toBeInTheDocument();
    const day = screen.getByLabelText<HTMLInputElement>(TEXTS.common.date);
    expect(day.min).toBe('2026-12-01');
    expect(day.max).toBe('2026-12-06');
  });

  it('休業日を追加すると、範囲の日を書く', async () => {
    open();
    fireEvent.change(await screen.findByLabelText(TEXTS.common.date), {
      target: { value: '2026-12-06' },
    });
    fireEvent.change(screen.getByLabelText(TEXTS.adminEditionDetail.memoOptional), {
      target: { value: '展示日' },
    });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminEditionDetail.setClosed }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/admin/business-calendar', 'PUT', {
        days: [{ day: '2026-12-06', isHoliday: true, note: '展示日' }],
      }),
    );
  });

  it('人数は、決めた役割の下限と上限を保存する（上限0は無制限）', async () => {
    open();
    fireEvent.click(await screen.findByRole('button', { name: '模擬店' }));
    expect(screen.getByLabelText(TEXTS.adminEditionDetail.minimum)).toHaveValue(2);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminEditionDetail.saveHeadcount }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/fiscal-years/y2/headcount-rules/shop', 'PUT', [
        { role: 'cook', min: 2, max: 0 },
      ]),
    );
  });

  it('追加項目は部品で作り、保存の本文は schema と uiSchema にする（委員会が記入）', async () => {
    open();
    fireEvent.click(await screen.findByRole('button', { name: '短い文' }));
    fireEvent.change(await screen.findByLabelText('項目名'), { target: { value: '連絡先' } });
    expect(screen.getByRole('checkbox', { name: '委員会が記入' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminEditionDetail.saveExtraItems }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith(
        '/fiscal-years/y2/participation-extra-schemas/shop',
        'PUT',
        expect.any(Object),
      ),
    );
    const call = vi
      .mocked(v1)
      .mock.calls.find(([p]) => p === '/fiscal-years/y2/participation-extra-schemas/shop');
    const body = call?.[2] as {
      schema: { properties: Record<string, { type: string; title: string }> };
    };
    expect(Object.keys(body)).toEqual(['schema', 'uiSchema']);
    expect(Object.values(body.schema.properties)).toEqual([
      expect.objectContaining({ type: 'string', title: '連絡先' }),
    ]);
  });

  it('画面で直せない形の定義は、消さずに JSON で直す', async () => {
    const pattern = {
      schema: { type: 'object', properties: { code: { type: 'string', pattern: '^a' } } },
      uiSchema: { 'ui:order': ['code'] },
    };
    open({ ...data, extras: { ...data.extras, shop: pattern } });
    expect(await screen.findByText(TEXTS.adminEditionDetail.extraJsonNotice)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(TEXTS.adminForm.itemDefinition), {
      target: { value: '{' },
    });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.adminEditionDetail.saveExtraItems }));
    expect(await screen.findByText(TEXTS.adminForm.invalidJson)).toBeInTheDocument();
    expect(v1).not.toHaveBeenCalledWith(
      '/fiscal-years/y2/participation-extra-schemas/shop',
      'PUT',
      expect.anything(),
    );
  });

  it('休眠の確認は次の年度の id で、何も変えずに数える', async () => {
    vi.mocked(v1).mockResolvedValueOnce({
      count: 1,
      people: [{ personId: 'p', displayName: '山田' }],
    });
    open();
    fireEvent.click(
      await screen.findByRole('button', { name: TEXTS.adminEditionDetail.countTargets }),
    );
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/fiscal-years/y3/dormancy', 'POST', { dryRun: true }),
    );
    expect(await screen.findByText(TEXTS.adminEditionDetail.targetCount(1))).toBeInTheDocument();
  });

  it('前年からの写しは、写し元を選んで確認のあとに実行する', async () => {
    vi.mocked(v1).mockResolvedValueOnce({ copied: 3, graduated: 1, inactive: 0, existing: 0 });
    open();
    const section = within(
      (
        await screen.findByRole('heading', { name: TEXTS.adminEditionDetail.copyStaffFromLastYear })
      ).closest('section') as HTMLElement,
    );
    fireEvent.click(section.getByRole('button', { name: TEXTS.adminEditionDetail.copy }));
    const dialog = within(await screen.findByRole('alertdialog'));
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.adminEditionDetail.copy }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/fiscal-years/y2/staff-rollover', 'POST', {
        fromFiscalYearId: 'y1',
      }),
    );
  });
});
