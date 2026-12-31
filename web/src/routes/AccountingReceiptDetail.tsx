import { useState } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';
import { Button, Card, CardContent, CardHeader, CardTitle, Textarea, toast } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { PdfPreview } from '@/components/PdfPreview';
import { ReceiptDeleteButton } from '@/components/ReceiptDeleteButton';
import {
  receiptApi,
  sourceName,
  yen,
  type AccountingBudget,
  type AccountingMe,
  type AccountingReceipt,
} from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;

export type AccountingReceiptDetailData = {
  fiscalYear: FiscalYearRef;
  receipt: AccountingReceipt;
  budget: AccountingBudget;
  me: AccountingMe | null;
};

/** 状態の印（購入先の横に出す） */
function StatusMark({ receipt }: { receipt: AccountingReceipt }) {
  const label =
    receipt.status === 'confirmed'
      ? T.receiptStatusConfirmed(receipt.receiptNo ?? 0)
      : receipt.status === 'returned'
        ? T.receiptStatusReturned
        : receipt.status === 'submitted'
          ? T.receiptStatusSubmitted
          : T.receiptStatusDraft;
  const tone =
    receipt.status === 'confirmed'
      ? 'border-emerald-300 bg-emerald-50 text-emerald-800'
      : receipt.status === 'returned'
        ? 'border-red-300 bg-red-50 text-red-800'
        : receipt.status === 'submitted'
          ? 'border-amber-300 bg-amber-50 text-amber-900'
          : 'border-border bg-muted text-muted-foreground';
  return (
    <span className={`rounded-full border px-2.5 py-0.5 text-xs font-medium ${tone}`}>{label}</span>
  );
}

/** 会計の確認: 1件の領収書を確かめて、確定するか差し戻す。残りが足りなければ確定できず、融通へ */
export function AccountingReceiptDetail() {
  const { fiscalYear, receipt, budget, me } = useLoaderData<AccountingReceiptDetailData>();
  // 財源の名前は /accounting/me の sources から。取れなければ予算の一覧の名前で代える
  const sourceList = me?.sources ?? budget.sources.map((s) => ({ source: s.source, name: s.name }));
  const { revalidate } = useRevalidator();
  const navigate = useNavigate();
  const { run, pending, error } = useAction();

  const dept = budget.sources
    .find((s) => s.source === receipt.source)
    ?.departments.find((d) => d.deptId === receipt.deptId);
  const remaining = dept?.remainingYen ?? 0;
  const canManage = me?.canManage === true;
  const waiting = receipt.status === 'submitted';
  const short = waiting && receipt.amountYen > remaining;

  const lines = receipt.lines ?? [];
  const lineSum = lines.reduce((n, l) => n + l.amountYen, 0);
  const mismatch = lines.length > 0 && lineSum !== receipt.amountYen;
  // 同じ購入先・日付・金額の領収書は、止めずに知らせる（同じ PDF は提出の時点で止まっている）
  const duplicates = receipt.status === 'confirmed' ? [] : (receipt.duplicateOf ?? []);
  const canConfirm = canManage && waiting && !short && !mismatch && lines.length > 0;
  const canReturn = canManage && waiting;

  const [reason, setReason] = useState('');
  const [returning, setReturning] = useState(false);

  const returnBack = () =>
    void run(() => receiptApi.return(fiscalYear.id, receipt.id, reason.trim()), {
      onSuccess: () => {
        toast.success(T.receiptReturnDone);
        setReturning(false);
        void revalidate();
      },
    });

  const confirm = () =>
    void run(() => receiptApi.confirm(fiscalYear.id, receipt.id), {
      onSuccess: (res) => {
        toast.success(T.receiptConfirmDone(res.receiptNo));
        void revalidate();
      },
    });

  // 原本を受け取った（紙の原本だけ。会計の担当・管理者が残す）
  const setPaper = (received: boolean) =>
    void run(() => receiptApi.setPaperReceived(fiscalYear.id, receipt.id, received), {
      onSuccess: () => {
        toast.success(T.receiptPaperReceivedDone);
        void revalidate();
      },
    });

  return (
    <Page width="wide">
      <button
        type="button"
        className="text-muted-foreground hover:text-foreground mb-2 text-sm"
        onClick={() => void navigate('/accounting/receipts')}
      >
        {waiting ? T.receiptBackToWaiting : T.receiptBackToDraft}
      </button>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            <span>{receipt.payee || T.receiptPayeeNone}</span>
            <StatusMark receipt={receipt} />
          </span>
        }
        intro={
          receipt.submittedByName && receipt.submittedOn
            ? T.receiptSubmittedBy(receipt.submittedByName, receipt.submittedOn)
            : `${receipt.payerName}・${receipt.deptName}・${sourceName(sourceList, receipt.source)}`
        }
      />
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)_minmax(0,0.9fr)] lg:items-start">
        <Card>
          <CardHeader>
            <CardTitle>{T.receiptCardPdf}</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-4">
            {receipt.fileId ? (
              <PdfPreview
                key={receipt.fileId}
                title={T.receiptCardPdf}
                src={receiptApi.pdfUrl(fiscalYear.id, receipt.id)}
                className="h-[70vh]"
              />
            ) : (
              <p className="text-muted-foreground text-sm">{T.receiptPdfNone}</p>
            )}
            <dl className="grid grid-cols-[6rem_1fr] gap-y-2 text-sm">
              <dt className="text-muted-foreground">{T.receiptOriginal}</dt>
              <dd>
                {receipt.originalKind === 'pdf' ? T.receiptOriginalPdf : T.receiptOriginalPaper}
              </dd>
            </dl>
            {receipt.originalKind === 'paper' && (
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  className="size-4"
                  checked={receipt.paperReceived}
                  disabled={!canManage || pending}
                  onChange={(e) => setPaper(e.target.checked)}
                />
                {T.receiptPaperReceived}
              </label>
            )}
          </CardContent>
        </Card>
        <div className="grid gap-6">
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardBasic}</CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="grid grid-cols-[6rem_1fr] gap-y-2 text-sm">
                <dt className="text-muted-foreground">{T.receiptPurchasedOn}</dt>
                <dd>{receipt.purchasedOn ?? '—'}</dd>
                <dt className="text-muted-foreground">{T.receiptAmount}</dt>
                <dd>{T.receiptAmountValue(yen(receipt.amountYen))}</dd>
                <dt className="text-muted-foreground">{T.receiptAddressee}</dt>
                <dd>{receipt.addressee || '—'}</dd>
                <dt className="text-muted-foreground">{T.receiptDocumentKind}</dt>
                <dd>
                  {
                    T.receiptDocKinds[
                      (receipt.documentKind as 'receipt' | 'invoice' | 'other') ?? 'receipt'
                    ]
                  }
                </dd>
              </dl>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardLines}</CardTitle>
            </CardHeader>
            <CardContent>
              <div className="text-muted-foreground mb-2 hidden grid-cols-[6rem_1fr_auto] gap-3 px-1 text-xs md:grid">
                <span>{T.receiptLineKind}</span>
                <span>
                  {T.receiptHeadName} · {T.receiptHeadQty} · {T.receiptHeadUnit}
                </span>
                <span>{T.receiptHeadAmount}</span>
              </div>
              <ul className="divide-y rounded-lg border">
                {lines.map((l) => (
                  <li
                    key={l.seq}
                    className="grid gap-1 px-4 py-3 text-sm md:grid-cols-[6rem_1fr_auto] md:items-center"
                  >
                    <span className="text-muted-foreground">{T.receiptLineKinds[l.kind]}</span>
                    <span className="min-w-0">
                      {l.name}
                      {l.kind === 'item' && l.quantity != null && l.unitPriceYen != null && (
                        <span className="text-muted-foreground ml-2">{`${l.quantity} × ${yen(l.unitPriceYen)}`}</span>
                      )}
                    </span>
                    <span className="font-medium">{T.receiptAmountValue(yen(l.amountYen))}</span>
                  </li>
                ))}
                <li className="grid gap-1 px-4 py-3 text-sm font-medium md:grid-cols-[6rem_1fr_auto]">
                  <span />
                  <span>{T.receiptTotalLine}</span>
                  <span>{T.receiptAmountValue(yen(receipt.amountYen))}</span>
                </li>
              </ul>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardSource}</CardTitle>
            </CardHeader>
            <CardContent>
              <dl className="grid grid-cols-[6rem_1fr] gap-y-2 text-sm">
                <dt className="text-muted-foreground">{T.receiptPayer}</dt>
                <dd>{receipt.payerName}</dd>
                <dt className="text-muted-foreground">{T.receiptDept}</dt>
                <dd>{receipt.deptName}</dd>
                <dt className="text-muted-foreground">{T.receiptSource}</dt>
                <dd>{sourceName(sourceList, receipt.source)}</dd>
              </dl>
            </CardContent>
          </Card>
        </div>
        <Card>
          <CardHeader>
            <CardTitle>{T.receiptCardCheck}</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-4">
            {receipt.status === 'returned' && receipt.returnReason && (
              <ErrorAlert>{T.receiptReturnedNote(receipt.returnReason)}</ErrorAlert>
            )}
            <ul className="grid gap-2 text-sm" aria-label={T.receiptConfirmSection}>
              <li className="flex items-center gap-2">
                <span aria-hidden>{mismatch ? '⚠' : '✓'}</span>
                {mismatch
                  ? T.receiptSumMismatch(yen(lineSum), yen(receipt.amountYen))
                  : T.receiptCheckSumOk}
              </li>
              <li className="flex items-center gap-2">
                <span aria-hidden>{duplicates.length > 0 ? '⚠' : '✓'}</span>
                {duplicates.length > 0 ? T.receiptDuplicateWarning : T.receiptNoDuplicate}
              </li>
            </ul>
            {duplicates.length > 0 && (
              <ul className="grid gap-1 text-sm">
                {duplicates.map((id) => (
                  <li key={id}>
                    <button
                      type="button"
                      className="underline underline-offset-2"
                      onClick={() => void navigate(`/accounting/receipts/${id}`)}
                    >
                      {T.receiptOpenOther}
                    </button>
                  </li>
                ))}
              </ul>
            )}
            <dl className="grid grid-cols-[1fr_auto] gap-y-1 border-t pt-3 text-sm">
              <dt>{T.receiptRemainingNow(receipt.deptName)}</dt>
              <dd>{T.receiptAmountValue(yen(remaining))}</dd>
              <dt>{T.receiptThisReceipt}</dt>
              <dd>{T.receiptAmountValue(`-${yen(receipt.amountYen)}`)}</dd>
              {receipt.status !== 'confirmed' && (
                <>
                  <dt className={`font-medium ${short ? 'text-destructive' : ''}`}>
                    {T.receiptAfterConfirm}
                  </dt>
                  <dd className={`font-medium ${short ? 'text-destructive' : ''}`}>
                    {T.receiptAmountValue(yen(remaining - receipt.amountYen))}
                  </dd>
                </>
              )}
            </dl>
            {short && (
              <div className="grid gap-2">
                <ErrorAlert>{T.receiptShortage}</ErrorAlert>
                <Button variant="outline" onClick={() => void navigate('/accounting/budget')}>
                  {T.receiptTransfer}
                </Button>
              </div>
            )}
            {error && <ErrorAlert>{error}</ErrorAlert>}
            {waiting && canManage && (
              <div className="grid gap-2">
                <p className="text-muted-foreground text-xs">{T.receiptConfirmNote}</p>
                <Button className="w-full" disabled={!canConfirm || pending} onClick={confirm}>
                  {T.receiptConfirm}
                </Button>
                {canReturn && !returning && (
                  <Button
                    className="w-full"
                    variant="outline"
                    disabled={pending}
                    onClick={() => setReturning(true)}
                  >
                    {T.receiptReturn}
                  </Button>
                )}
                {canReturn && returning && (
                  <div className="grid gap-2">
                    <label className="text-sm font-medium" htmlFor="receipt-return-reason">
                      {T.receiptReturnReasonLabel}
                    </label>
                    <Textarea
                      id="receipt-return-reason"
                      value={reason}
                      maxLength={500}
                      placeholder={T.receiptReturnReasonHint}
                      onChange={(e) => setReason(e.target.value)}
                    />
                    <div className="flex gap-2">
                      <Button disabled={pending || reason.trim() === ''} onClick={returnBack}>
                        {T.receiptReturn}
                      </Button>
                      <Button
                        variant="outline"
                        disabled={pending}
                        onClick={() => setReturning(false)}
                      >
                        {T.receiptBackToList}
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            )}
            {receipt.status === 'draft' || receipt.status === 'returned' ? (
              <Button
                variant="outline"
                onClick={() => void navigate(`/accounting/receipts/${receipt.id}/edit`)}
              >
                {receipt.status === 'returned' ? T.receiptResubmit : T.receiptEditLink}
              </Button>
            ) : null}
            <ReceiptDeleteButton
              fiscalYearId={fiscalYear.id}
              receipt={receipt}
              run={run}
              pending={pending}
            />
          </CardContent>
        </Card>
      </div>
    </Page>
  );
}
