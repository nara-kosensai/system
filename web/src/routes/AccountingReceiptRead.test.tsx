// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { receiptApi, type AccountingBudget, type AccountingReceipt } from '@/lib/accounting';
import { uploadAttachment } from '@/lib/attachmentUpload';
import { ProblemError } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '../test/renderRoute';
import { AccountingReceiptEdit } from './AccountingReceiptEdit';
import { AccountingReceiptNew } from './AccountingReceiptNew';

vi.mock('@/components/PdfPreview', () => ({ PdfPreview: () => null }));
vi.mock('@/lib/attachmentUpload', () => ({ uploadAttachment: vi.fn() }));

const T = TEXTS.accounting;
const sources = [{ source: 'committee_fee', name: '委員会費' }];
const common = {
  fiscalYear: { id: 'fy', name: '第1回' },
  budget: {
    sources: [
      {
        ...sources[0],
        totalYen: 1000,
        unallocatedYen: 0,
        departments: [
          {
            deptId: 'd1',
            deptName: '企画部',
            allocatedYen: 1000,
            transferYen: 0,
            spentYen: 0,
            pendingYen: 0,
            remainingYen: 1000,
          },
        ],
      },
    ],
    movements: [],
  } as unknown as AccountingBudget,
  access: { canManage: false, canView: true, sources },
};
const receipt = {
  id: 'r1',
  status: 'draft',
  source: 'committee_fee',
  deptId: 'd1',
  deptName: '企画部',
  payerPersonId: 'p1',
  payerName: '登録した人',
  paymentKind: 'advance',
  originalKind: 'paper',
  paperReceived: false,
  amountYen: 0,
  fileId: 'f1',
  lines: [],
} as unknown as AccountingReceipt;
const EDIT = '/accounting/receipts/r1/edit';
const editRoute = {
  path: '/accounting/receipts/:id/edit',
  element: <AccountingReceiptEdit />,
  loader: () => ({ ...common, receipt }),
};

/** 登録の画面で PDF と部署を選ぶ */
async function fillNew() {
  const view = renderRoute(
    '/new',
    { path: '/new', element: <AccountingReceiptNew />, loaderData: common },
    [editRoute],
  );
  fireEvent.change(await screen.findByLabelText(T.receiptDept), { target: { value: 'd1' } });
  fireEvent.change(view.container.querySelector('#rn-pdf') as HTMLInputElement, {
    target: { files: [new File(['%PDF-'], 'a.pdf', { type: 'application/pdf' })] },
  });
  return view;
}

describe('領収書の AI の読み取り', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.mocked(uploadAttachment).mockResolvedValue({ id: 'f1' } as never);
    vi.spyOn(receiptApi, 'register').mockResolvedValue({ id: 'r1' });
  });

  it('登録の画面で押すと、下書きに登録し、次の画面で1回だけ読み取って欄を埋める', async () => {
    const read = vi.spyOn(receiptApi, 'read').mockResolvedValue({
      payee: '文具店',
      purchasedOn: '2026-10-02',
      amountYen: 300,
      lines: [{ kind: 'item', name: 'ペン', quantity: '3', unitPriceYen: 100, amountYen: 300 }],
    });
    const { router } = await fillNew();
    fireEvent.click(screen.getByRole('button', { name: T.receiptRead }));
    expect(await screen.findByDisplayValue('文具店')).toBeInTheDocument();
    expect(screen.getByDisplayValue('ペン')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe(EDIT);
    expect(router.state.location.state).toBeNull(); // 開き直しでは読まない
    expect(read).toHaveBeenCalledTimes(1);
  });

  it('読み取り中は、そのことだけを出す（空欄の不足は出さず、入力も止める）', async () => {
    let finish: (v: Awaited<ReturnType<typeof receiptApi.read>>) => void = () => {};
    vi.spyOn(receiptApi, 'read').mockReturnValue(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    await fillNew();
    fireEvent.click(screen.getByRole('button', { name: T.receiptRead }));
    expect(await screen.findByText(T.receiptReadingNote)).toBeInTheDocument();
    expect(screen.queryByText(T.receiptDateMissing)).toBeNull();
    expect(screen.getByLabelText(T.receiptPurchasedOn)).toBeDisabled();

    // 終わったら、読めなかった所だけを知らせる
    finish({ payee: '文具店', purchasedOn: null, amountYen: 300, lines: [] });
    expect(await screen.findByText(T.receiptDateMissing)).toBeInTheDocument();
    expect(screen.queryByText(T.receiptReadingNote)).toBeNull();
    expect(screen.getByLabelText(T.receiptPurchasedOn)).toBeEnabled();
  });

  it('手で入力を選ぶと、読み取らない', async () => {
    const read = vi.spyOn(receiptApi, 'read');
    const { router } = await fillNew();
    fireEvent.click(screen.getByRole('button', { name: T.receiptManual }));
    await waitFor(() => expect(router.state.location.pathname).toBe(EDIT));
    expect((await screen.findAllByRole('button', { name: T.receiptRead })).length).toBeGreaterThan(
      0,
    );
    expect(read).not.toHaveBeenCalled();
  });

  it('読み取りが使えないときは、手で入力するように知らせる', async () => {
    vi.spyOn(receiptApi, 'read').mockRejectedValue(
      new ProblemError('unavailable', 503, 'receipt-reader-unavailable'),
    );
    await fillNew();
    fireEvent.click(screen.getByRole('button', { name: T.receiptRead }));
    expect(await screen.findByText(T.receiptReadUnavailable)).toBeInTheDocument();
  });
});

describe('領収書の保存', () => {
  it('開いている間に提出されていたら、直せない理由を出す', async () => {
    vi.spyOn(receiptApi, 'update').mockRejectedValue(
      new ProblemError('conflict', 409, 'receipt-not-editable'),
    );
    renderRoute(EDIT, {
      path: editRoute.path,
      element: editRoute.element,
      loaderData: editRoute.loader(),
    });
    const [save] = await screen.findAllByRole('button', { name: T.receiptSaveDraft });
    fireEvent.click(save as HTMLElement);
    expect(await screen.findByText(T.receiptEditSubmitted)).toBeInTheDocument();
  });
});
