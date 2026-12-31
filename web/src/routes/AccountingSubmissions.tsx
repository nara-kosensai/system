import { useState } from 'react';
import { useLoaderData, useNavigate } from 'react-router';
import { Button } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { Page, PageHeader } from '@/components/Page';
import { YokarikinFormDialog } from '@/components/YokarikinFormDialog';
import { yen, type AccountingSubmissionItem, type AccountingSubmissionList } from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';

const T = TEXTS.accounting;

export type AccountingSubmissionsData = { fiscalYear: FiscalYearRef; list: AccountingSubmissionList };

/** 提出の一覧。右上の「領収書を選択」で選ぶ画面へ。行を押すと詳細へ */
export function AccountingSubmissions() {
  const { fiscalYear, list } = useLoaderData<AccountingSubmissionsData>();
  const navigate = useNavigate();
  const stateOf = (s: AccountingSubmissionItem) => (s.recorded ? T.subStatusRecorded : T.subStatusDraft);
  const [showInvoiceForm, setShowInvoiceForm] = useState(false);

  return (
    <Page width="wide">
      <PageHeader
        title={T.subTitle}
        intro={T.subIntro}
        actions={
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" onClick={() => setShowInvoiceForm(true)}>{T.yfInvoiceOpen}</Button>
            <Button onClick={() => void navigate('/accounting/submissions/new')}>{T.subSelectReceipts}</Button>
          </div>
        }
      />
      {showInvoiceForm && (
        <YokarikinFormDialog kind="invoice" fiscalYearId={fiscalYear.id} open onOpenChange={(open) => !open && setShowInvoiceForm(false)} />
      )}
      {list.items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{T.subNone}</p>
      ) : (
        <ul className="divide-y overflow-hidden rounded-xl border bg-card">
          {list.items.map((s) => (
            <li key={s.id}>
              <button
                type="button"
                className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/50"
                onClick={() => void navigate(`/accounting/submissions/${s.id}`)}
              >
                <span className="min-w-0">
                  <span className="block font-medium">{s.title || s.createdOn}</span>
                  <span className="text-muted-foreground block text-sm">
                    {s.payOn ? `${T.subPayOn} ${s.payOn}` : `${T.subPayOn} ${T.subPayOnNone}`}・{s.receiptCount}{T.subReceipts}
                  </span>
                  <span className="text-muted-foreground mt-1 inline-block text-xs">{stateOf(s)}</span>
                </span>
                <span className="shrink-0 text-right font-medium">{T.subYen(yen(s.amountYen))}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Page>
  );
}
