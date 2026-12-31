// @vitest-environment jsdom
import type { AccountingSourceBudget } from '@/lib/accounting';
import { ProblemError, v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { BudgetTotalsForm, parseYen } from './BudgetTotalsForm';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));

const T = TEXTS.accounting;
const KYOSAN = 'other_0123456789abcdef0123456789abcdef';

// 学生会: 委員会費 総額 80万（割当 70万）・予備費 20万（割当 0）。後援会 35万（割当 30万）。そのほか: 協賛 10万（割当 6万）
const sources = (): AccountingSourceBudget[] => [
  {
    source: 'committee_fee',
    name: '委員会費',
    totalYen: 800000,
    unallocatedYen: 100000,
    departments: [],
  },
  { source: 'reserve', name: '予備費', totalYen: 200000, unallocatedYen: 200000, departments: [] },
  {
    source: 'sponsor_aid',
    name: '後援会援助金',
    totalYen: 350000,
    unallocatedYen: 50000,
    departments: [],
  },
  { source: KYOSAN, name: '協賛', totalYen: 100000, unallocatedYen: 40000, departments: [] },
];

// 画面は、読み込み（loader）のあとに出る。出るまで待つ
const render = async () => {
  const onDone = vi.fn();
  const utils = renderRoute('/accounting/budget', {
    path: '/accounting/budget',
    element: <BudgetTotalsForm fiscalYearId="fy1" sources={sources()} onDone={onDone} />,
    loaderData: {},
  });
  await screen.findByRole('button', { name: T.totalsSave });
  return { ...utils, onDone };
};

// 新しく足した行の名前の入力（保存ずみの行にも placeholder があるので、id で選ぶ）
const newName = () => document.querySelector('[id^="bt-name-new-"]') as HTMLInputElement;
const save = () => userEvent.click(screen.getByRole('button', { name: T.totalsSave }));
const putBody = (): unknown => vi.mocked(v1).mock.calls[0]?.[2];

beforeEach(() => {
  vi.mocked(v1).mockReset();
  vi.mocked(v1).mockResolvedValue(undefined);
});

describe('parseYen', () => {
  it('全角数字は半角に直し、空は 0、数字以外は保存できない（null）', () => {
    expect(parseYen('')).toBe(0);
    expect(parseYen('１２３')).toBe(123);
    expect(parseYen(' 5 ')).toBe(5);
    expect(parseYen('12,000')).toBeNull();
    expect(parseYen('abc')).toBeNull();
  });
});

describe('BudgetTotalsForm', () => {
  it('委員会費は、学生会の総額から予備費を引いた額を下に出す', async () => {
    const user = userEvent.setup();
    const { container } = await render();
    const total = container.querySelector('#bt-student') as HTMLInputElement;
    const reserve = container.querySelector('#bt-reserve') as HTMLInputElement;
    expect(
      screen.getByText(T.totalsCommittee, { exact: false }).closest('p')?.textContent,
    ).toContain('800,000');
    await user.clear(total);
    await user.type(total, '1000000');
    await user.clear(reserve);
    await user.type(reserve, '300000');
    expect(
      screen.getByText(T.totalsCommittee, { exact: false }).closest('p')?.textContent,
    ).toContain('700,000');
  });

  it('保存は1回の PUT /accounting/budget/sources で、全部の財源と、名前つきの行を送る', async () => {
    const user = userEvent.setup();
    const { onDone } = await render();
    await user.click(screen.getByRole('button', { name: T.totalsSave }));
    await waitFor(() => expect(v1).toHaveBeenCalledTimes(1));
    expect(v1).toHaveBeenCalledWith('/accounting/budget/sources', 'PUT', {
      fiscalYearId: 'fy1',
      items: [
        { source: 'committee_fee', totalYen: 800000 },
        { source: 'reserve', totalYen: 200000 },
        { source: 'sponsor_aid', totalYen: 350000 },
        { source: KYOSAN, name: '協賛', totalYen: 100000 },
      ],
      remove: [],
    });
    await waitFor(() => expect(onDone).toHaveBeenCalled());
  });

  it('全角の数字は半角にして送る', async () => {
    const user = userEvent.setup();
    const { container } = await render();
    const sponsor = container.querySelector('#bt-sponsor') as HTMLInputElement;
    await user.clear(sponsor);
    await user.type(sponsor, '４００００００');
    await save();
    await waitFor(() => expect(v1).toHaveBeenCalled());
    expect((putBody() as { items: unknown[] }).items).toContainEqual({
      source: 'sponsor_aid',
      totalYen: 4000000,
    });
  });

  it('予算を足すと、名前と総額の行が増え、名前だけで送る（協賛の placeholder）', async () => {
    const user = userEvent.setup();
    await render();
    await user.click(screen.getByRole('button', { name: T.totalsAddRow }));
    await user.type(newName(), '広告');
    await user.type(document.querySelector('[id^="bt-total-new-"]') as HTMLInputElement, '5000');
    await save();
    await waitFor(() => expect(v1).toHaveBeenCalled());
    expect((putBody() as { items: unknown[] }).items).toContainEqual({
      name: '広告',
      totalYen: 5000,
    });
  });

  it('保存ずみの行の「消す」は remove に入れ、未保存の行の「外す」はその場で外す', async () => {
    const user = userEvent.setup();
    await render();
    await user.click(screen.getByRole('button', { name: T.totalsAddRow }));
    await user.click(screen.getByRole('button', { name: T.totalsRemoveNew }));
    await user.click(screen.getByRole('button', { name: T.totalsRemoveSaved }));
    await save();
    await waitFor(() => expect(v1).toHaveBeenCalled());
    const body = putBody() as { items: { source?: string }[]; remove: string[] };
    expect(body.remove).toEqual([KYOSAN]);
    expect(body.items.some((i) => i.source === KYOSAN)).toBe(false);
    expect(body.items).toHaveLength(3);
  });

  it('割当済みを下回る額は、保存の前に知らせる（保存はできる）', async () => {
    const user = userEvent.setup();
    const { container } = await render();
    const sponsor = container.querySelector('#bt-sponsor') as HTMLInputElement;
    await user.clear(sponsor);
    await user.type(sponsor, '100');
    expect(screen.getByText(/後援会援助金は割当済みの 300,000円 を下回ります/)).toBeTruthy();
    expect(screen.getByRole('button', { name: T.totalsSave })).toBeEnabled();
  });

  it('予備費が学生会の総額より大きいと、理由を出して保存できない', async () => {
    const user = userEvent.setup();
    const { container } = await render();
    const reserve = container.querySelector('#bt-reserve') as HTMLInputElement;
    await user.clear(reserve);
    await user.type(reserve, '1200000');
    expect(screen.getByText(T.totalsNegative)).toBeTruthy();
    expect(screen.getByRole('button', { name: T.totalsSave })).toBeDisabled();
  });

  it('数字でない金額と、重なる・既定の名前は保存できない', async () => {
    const user = userEvent.setup();
    const { container } = await render();
    const sponsor = container.querySelector('#bt-sponsor') as HTMLInputElement;
    await user.clear(sponsor);
    await user.type(sponsor, 'abc');
    expect(screen.getByText(T.totalsInvalidAmount)).toBeTruthy();
    await user.clear(sponsor);
    await user.type(sponsor, '0');

    await user.click(screen.getByRole('button', { name: T.totalsAddRow }));
    await user.type(newName(), '協賛');
    expect(screen.getByText(T.totalsNameDuplicate)).toBeTruthy();
    await user.clear(newName());
    expect(screen.getByText(T.totalsNameRequired)).toBeTruthy();
    expect(screen.getByRole('button', { name: T.totalsSave })).toBeDisabled();
  });

  it('既定の財源の名前は、任意の予算に使えない', async () => {
    const user = userEvent.setup();
    await render();
    await user.click(screen.getByRole('button', { name: T.totalsAddRow }));
    await user.type(newName(), '予備費');
    expect(screen.getByText(T.totalsNameReserved)).toBeTruthy();
  });

  it('サーバーが止めたときは、問題の種類から分かる日本語を出す', async () => {
    vi.mocked(v1).mockRejectedValueOnce(
      new ProblemError('the budget source is used', 409, 'budget-source-in-use'),
    );
    await render();
    await save();
    expect(await screen.findByText(T.errSourceInUse)).toBeTruthy();
  });

  it('一つでも名前が正しくないと、サーバーへ送らない', async () => {
    const user = userEvent.setup();
    await render();
    await user.click(screen.getByRole('button', { name: T.totalsAddRow }));
    fireEvent.change(newName(), { target: { value: '' } });
    expect(screen.getByRole('button', { name: T.totalsSave })).toBeDisabled();
    expect(v1).not.toHaveBeenCalled();
  });
});
