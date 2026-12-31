// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ErrorAlert } from '@/components/Page';
import { receiptApi, type AccountingReceipt } from '@/lib/accounting';
import { ProblemError } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';
import { renderRoute } from '../test/renderRoute';
import { ReceiptDeleteButton } from './ReceiptDeleteButton';

const T = TEXTS.accounting;

function Screen({ canDelete }: { canDelete: boolean }) {
  const { run, pending, error } = useAction();
  const receipt = { id: 'r1', payee: '文具店', canDelete } as AccountingReceipt;
  return (
    <>
      <p>画面</p>
      <ReceiptDeleteButton fiscalYearId="fy" receipt={receipt} run={run} pending={pending} />
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </>
  );
}

const open = (canDelete = true) =>
  renderRoute('/r', { path: '/r', element: <Screen canDelete={canDelete} />, loaderData: null }, [
    { path: '/accounting/receipts', element: <p>一覧</p> },
  ]);

/** 削除を押し、確認の窓で答える */
async function press(answer: string) {
  fireEvent.click(await screen.findByRole('button', { name: T.receiptDelete }));
  const dialog = await screen.findByRole('alertdialog');
  expect(dialog).toHaveTextContent(T.receiptDeleteTitle('文具店'));
  const button = [...dialog.querySelectorAll('button')].find((b) => b.textContent === answer);
  fireEvent.click(button as HTMLElement);
}

describe('領収書・請求書の削除', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('確かめてから削除し、一覧へ戻る', async () => {
    const remove = vi.spyOn(receiptApi, 'remove').mockResolvedValue(undefined);
    open();
    await press(T.receiptDelete);
    expect(await screen.findByText('一覧')).toBeInTheDocument();
    expect(remove).toHaveBeenCalledWith('fy', 'r1');
  });

  it('やめると、削除しない', async () => {
    const remove = vi.spyOn(receiptApi, 'remove');
    open();
    await press(TEXTS.common.cancel);
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(remove).not.toHaveBeenCalled();
  });

  it('削除できないものには、ボタンを出さない', async () => {
    open(false);
    expect(await screen.findByText('画面')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: T.receiptDelete })).toBeNull();
  });

  it('開いている間に提出されていたら、理由を出す', async () => {
    vi.spyOn(receiptApi, 'remove').mockRejectedValue(
      new ProblemError('conflict', 409, 'receipt-not-deletable'),
    );
    open();
    await press(T.receiptDelete);
    expect(await screen.findByText(T.receiptDeleteSubmitted)).toBeInTheDocument();
  });
});
