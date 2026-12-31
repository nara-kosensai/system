import { useState, type FormEvent } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';
import { Button, Label } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader, Section } from '@/components/Page';
import { PdfPreview } from '@/components/PdfPreview';
import {
  receiptApi,
  yen,
  type AccountingBudget,
  type AccountingMe,
  type AccountingSource,
} from '@/lib/accounting';
import { personApi } from '@/lib/adminPeople';
import { toBase64 } from '@/components/forms/FileField';
import { uploadAttachment } from '@/lib/attachmentUpload';
import { submissionApi } from '@/lib/submissions';
import type { PersonHit } from '@/lib/documentsAdmin';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;
const selectClass = 'border-input bg-background h-9 w-full rounded-md border px-3 text-sm';
type Original = 'paper' | 'pdf';
type Payment = 'advance' | 'invoice' | 'cash_fund';

export type AccountingReceiptNewData = {
  fiscalYear: FiscalYearRef;
  budget: AccountingBudget;
  access: AccountingMe;
};

/** 選ぶカード。説明つきで、押した状態が分かるように */
function ChoiceCard({
  selected,
  title,
  desc,
  onClick,
}: {
  selected: boolean;
  title: string;
  desc: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={selected}
      onClick={onClick}
      className={`grid gap-1 rounded-lg border p-3 text-left text-sm ${selected ? 'border-primary bg-primary/5 ring-1 ring-primary' : 'hover:bg-muted'}`}
    >
      <span className="font-medium">{title}</span>
      <span className="text-muted-foreground text-xs">{desc}</span>
    </button>
  );
}

/**
 * 領収書の登録（1画面目）。左に PDF、右に基本の項目だけ。
 * 登録すると下書きになり、購入先・日付・金額・明細は次の画面で入れる。
 */
export function AccountingReceiptNew() {
  const { fiscalYear, budget, access } = useLoaderData<AccountingReceiptNewData>();
  const { revalidate } = useRevalidator();
  const navigate = useNavigate();
  const { run, pending, error } = useAction();
  const [pdf, setPdf] = useState<File | null>(null);
  const [original, setOriginal] = useState<Original>('paper');
  const [paymentKind, setPaymentKind] = useState<Payment>('advance');
  const [source, setSource] = useState<AccountingSource>('committee_fee');
  const [deptId, setDeptId] = useState('');
  const [payer, setPayer] = useState<{ id: string; name: string } | null>(null);
  const [changingPayer, setChangingPayer] = useState(false);
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[] | null>(null);

  const sourceBudget = budget.sources.find((s) => s.source === source);
  const depts = sourceBudget?.departments ?? [];
  const dept = depts.find((d) => d.deptId === deptId);
  const canSubmit = !pending && pdf !== null && deptId !== '';

  const search = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setHits(await personApi.search(q.trim()));
    });
  };

  // 下書きに登録して、次の画面へ。readWithAI なら、次の画面で AI の読み取りを始める
  const register = (readWithAI: boolean) => {
    if (!canSubmit || pdf === null) return;
    void run(
      async () => {
        // PDF を先に送り、その id を下書きに付ける。立替えた人を省くと、登録した本人になる
        const file = await uploadAttachment(pdf, submissionApi, toBase64);
        return receiptApi.register({
          fiscalYearId: fiscalYear.id,
          source,
          deptId,
          ...(payer ? { payerPersonId: payer.id } : {}),
          paymentKind,
          amountYen: 0,
          originalKind: original,
          paperReceived: false,
          fileId: file.id,
          lines: [],
        });
      },
      {
        success: T.receiptRegistered,
        onSuccess: (res) => {
          void revalidate();
          void navigate(`/accounting/receipts/${res.id}/edit`, {
            state: readWithAI ? { readWithAI: true } : null,
          });
        },
      },
    );
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    register(true);
  };

  return (
    <Page width="wide">
      <PageHeader title={T.receiptNew} intro={T.receiptsIntro} />
      <form onSubmit={submit} className="grid gap-6 md:grid-cols-2" aria-label={T.receiptNew}>
        <Section title={T.receiptPdfTitle}>
          <div className="grid gap-3">
            <input
              id="rn-pdf"
              type="file"
              accept="application/pdf"
              className="sr-only"
              onChange={(e) => setPdf(e.target.files?.[0] ?? null)}
            />
            {pdf ? (
              <PdfPreview src={pdf} title={T.receiptPdfTitle} className="h-[60vh]" />
            ) : (
              <div className="flex min-h-60 items-center justify-center rounded-lg border border-dashed p-4 text-center text-sm text-muted-foreground">
                {T.receiptPdfRequired}
              </div>
            )}
            <div className="flex items-center justify-between gap-3 text-sm">
              <span className="min-w-0 truncate">{pdf ? pdf.name : ''}</span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => document.getElementById('rn-pdf')?.click()}
              >
                {pdf ? T.receiptPdfReplace : T.receiptPdfPick}
              </Button>
            </div>
          </div>
        </Section>
        <Section title={T.receiptRegister}>
          <div className="grid gap-5">
            <div className="grid gap-2">
              <span className="text-sm font-medium">{T.receiptOriginal}</span>
              <div className="grid gap-2 sm:grid-cols-2">
                <ChoiceCard
                  selected={original === 'paper'}
                  title={T.receiptOriginalPaper}
                  desc={T.receiptOriginalPaperDesc}
                  onClick={() => setOriginal('paper')}
                />
                <ChoiceCard
                  selected={original === 'pdf'}
                  title={T.receiptOriginalPdf}
                  desc={T.receiptOriginalPdfDesc}
                  onClick={() => setOriginal('pdf')}
                />
              </div>
            </div>
            <div className="grid gap-2">
              <span className="text-sm font-medium">{T.receiptPaymentKind}</span>
              <div className="grid gap-2 sm:grid-cols-3">
                <ChoiceCard
                  selected={paymentKind === 'advance'}
                  title={T.receiptPayAdvance}
                  desc={T.receiptPayAdvanceDesc}
                  onClick={() => setPaymentKind('advance')}
                />
                <ChoiceCard
                  selected={paymentKind === 'invoice'}
                  title={T.receiptPayInvoice}
                  desc={T.receiptPayInvoiceDesc}
                  onClick={() => setPaymentKind('invoice')}
                />
                <ChoiceCard
                  selected={paymentKind === 'cash_fund'}
                  title={T.receiptPayCashFund}
                  desc={T.receiptPayCashFundDesc}
                  onClick={() => setPaymentKind('cash_fund')}
                />
              </div>
            </div>
            <div className="grid gap-2">
              <span className="text-sm font-medium">{T.receiptPayer}</span>
              <div className="flex items-center gap-3 text-sm">
                <span>{payer ? payer.name : T.receiptPayerSelf}</span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setChangingPayer((v) => !v)}
                >
                  {T.receiptChangePayer}
                </Button>
              </div>
              {changingPayer && (
                <div className="grid gap-2">
                  <div className="flex gap-2">
                    <input
                      className={selectClass}
                      value={q}
                      onChange={(e) => setQ(e.target.value)}
                      placeholder={T.receiptPayerSearch}
                      aria-label={T.receiptPayerSearch}
                    />
                    <Button
                      type="button"
                      variant="outline"
                      disabled={pending || q.trim() === ''}
                      onClick={search}
                    >
                      {T.receiptPayerSearch}
                    </Button>
                  </div>
                  {hits && (
                    <ul className="divide-y rounded-lg border">
                      {hits.map((h) => (
                        <li
                          key={h.id}
                          className="flex items-center justify-between gap-3 px-3 py-2"
                        >
                          <span className="min-w-0 text-sm">{h.displayName}</span>
                          <Button
                            size="sm"
                            type="button"
                            variant="outline"
                            onClick={() => {
                              setPayer({ id: h.id, name: h.displayName });
                              setHits(null);
                              setChangingPayer(false);
                            }}
                          >
                            {T.receiptPayer}
                          </Button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label htmlFor="rn-source">{T.receiptSource}</Label>
                <select
                  id="rn-source"
                  className={selectClass}
                  value={source}
                  onChange={(e) => {
                    setSource(e.target.value);
                    setDeptId('');
                  }}
                >
                  {access.sources.map((s) => (
                    <option key={s.source} value={s.source}>
                      {s.name}
                    </option>
                  ))}
                </select>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="rn-dept">{T.receiptDept}</Label>
                <select
                  id="rn-dept"
                  className={selectClass}
                  value={deptId}
                  onChange={(e) => setDeptId(e.target.value)}
                >
                  <option value="">{T.receiptDeptPick}</option>
                  {depts.map((d) => (
                    <option key={d.deptId} value={d.deptId}>
                      {d.deptName}
                    </option>
                  ))}
                </select>
              </div>
            </div>
            {dept && (
              <p className="text-muted-foreground text-sm">
                {T.receiptRemainingLine(dept.deptName, yen(dept.remainingYen))}
              </p>
            )}
            {error && <ErrorAlert>{error}</ErrorAlert>}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={!canSubmit}>
                {T.receiptRead}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={!canSubmit}
                onClick={() => register(false)}
              >
                {T.receiptManual}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => void navigate('/accounting/receipts')}
              >
                {T.receiptBackToList}
              </Button>
            </div>
          </div>
        </Section>
      </form>
    </Page>
  );
}
