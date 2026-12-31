import { useNavigate } from 'react-router';
import { Button } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { receiptApi, type AccountingReceipt } from '@/lib/accounting';
import { ProblemError } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import type { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;

/** 領収書・請求書を削除するボタン。削除できる人・状態のときだけ出す（サーバーの canDelete に従う） */
export function ReceiptDeleteButton({
  fiscalYearId,
  receipt,
  run,
  pending,
}: {
  fiscalYearId: string;
  receipt: AccountingReceipt;
  /** 画面の useAction（失敗を、画面のほかの操作と同じ所に出す） */
  run: ReturnType<typeof useAction>['run'];
  pending: boolean;
}) {
  const confirm = useConfirm();
  const navigate = useNavigate();
  if (!receipt.canDelete) return null;

  const remove = async () => {
    const ok = await confirm({
      title: T.receiptDeleteTitle(receipt.payee),
      description: T.receiptDeleteDescription,
      confirmLabel: T.receiptDelete,
      destructive: true,
    });
    if (!ok) return;
    await run(
      () =>
        receiptApi.remove(fiscalYearId, receipt.id).catch((e: unknown) => {
          throw e instanceof ProblemError && e.problem === 'receipt-not-deletable'
            ? new Error(T.receiptDeleteSubmitted)
            : e;
        }),
      {
        success: T.receiptDeleteDone,
        onSuccess: () => void navigate('/accounting/receipts', { replace: true }),
      },
    );
  };

  return (
    <Button
      type="button"
      variant="outline"
      className="text-destructive"
      disabled={pending}
      onClick={() => void remove()}
    >
      {T.receiptDelete}
    </Button>
  );
}
