// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { editionProblem, type AdminFiscalYear } from '@/lib/documentsAdmin';
import { renderRoute } from '@/test/renderRoute';
import { AdminEditions } from './AdminEditions';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(() => Promise.resolve({ id: 'new' })),
}));
import { v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

const years: AdminFiscalYear[] = [
  {
    id: 'y2',
    number: 2026,
    name: '2026年度',
    status: 'prep',
    isCurrent: true,
    days: ['2026-12-05', '2026-12-06'],
    prepFrom: '2026-12-01',
  },
  { id: 'y1', number: 2025, name: '2025年度', status: 'closed', isCurrent: false, days: [] },
];

const open = (list: AdminFiscalYear[]) =>
  renderRoute('/admin/editions', {
    path: '/admin/editions',
    element: <AdminEditions />,
    loaderData: { years: list },
  });
const type = (label: RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe('年度（SPEC-10 10-FR-01）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(v1).mockResolvedValue({ id: 'new' });
  });

  it('最初の年度は、作ってそのまま今の年度にする。追加を押していない日も含める', async () => {
    open([]);
    expect(await screen.findByText(TEXTS.common.noEdition)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.create }));
    const dialog = within(
      await screen.findByRole('dialog', { name: TEXTS.adminEditions.createEdition }),
    );
    type(/^年度（西暦）/, '2026');
    type(/^会期の日/, '2026-11-01');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.add }));
    type(/^会期の日/, '2026-10-31');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.create }));
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/fiscal-years/new/current', 'POST'));
    expect(v1).toHaveBeenCalledWith('/fiscal-years', 'POST', {
      number: 2026,
      days: ['2026-10-31', '2026-11-01'],
    });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('今の年度があるときは、作っても切り替えない。西暦は次の年から始め、西暦でないものと同じ年度は送らない', async () => {
    open(years);
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.create }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(screen.getByLabelText(/^年度（西暦）/)).toHaveValue(2027);
    type(/^年度（西暦）/, '60');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.create }));
    // 範囲の外は、入力欄の min・max で止まる（送っても同じ規則で断る）
    expect(screen.getByLabelText(/^年度（西暦）/)).toBeInvalid();
    expect(editionProblem({ number: 60, days: [], prepFrom: '' }, years)).toBe(
      TEXTS.adminEditions.yearInvalid,
    );
    expect(v1).not.toHaveBeenCalled();
    type(/^年度（西暦）/, '2025');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.create }));
    expect(await dialog.findByText(TEXTS.adminEditions.numberTaken(2025))).toBeInTheDocument();
    expect(v1).not.toHaveBeenCalled();
    type(/^年度（西暦）/, '2027');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.create }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(v1).toHaveBeenCalledTimes(1);
  });

  it('編集は変更だけを送り、準備の開始が会期の初日以後なら止める', async () => {
    open(years);
    fireEvent.click((await screen.findAllByRole('button', { name: TEXTS.common.edit }))[0]!);
    const dialog = within(
      await screen.findByRole('dialog', { name: TEXTS.adminEditions.editEdition(2026) }),
    );
    expect(screen.queryByLabelText(/^年度（西暦）/)).toBeNull();
    type(/^準備の開始/, '2026-12-05');
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.save }));
    expect(await dialog.findByText(TEXTS.adminEditions.prepareBeforeFirst)).toBeInTheDocument();
    type(/^準備の開始/, '2026-11-30');
    fireEvent.click(
      dialog.getByRole('button', { name: TEXTS.adminEditions.removeDay('2026/12/6') }),
    );
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/fiscal-years/y2', 'PATCH', {
        days: ['2026-12-05'],
        prepFrom: '2026-11-30',
      }),
    );
  });

  it('今の年度は、確認してから切り替える', async () => {
    open(years);
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.adminEditions.makeCurrent }));
    expect(v1).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.adminEditions.switch }));
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/fiscal-years/y1/current', 'POST'));
  });
});
