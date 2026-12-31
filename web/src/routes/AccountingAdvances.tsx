import { useState } from 'react';
import { ChevronRight } from 'lucide-react';
import { useLoaderData, useNavigate } from 'react-router';
import { Button, Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { Page, PageHeader } from '@/components/Page';
import { yen, type AccountingAdvanceList } from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';

const T = TEXTS.accounting;

export type AccountingAdvancesData = { fiscalYear: FiscalYearRef; advances: AccountingAdvanceList };
type Person = AccountingAdvanceList['items'][number];
type State = 'paper' | 'waiting' | 'ready';

/** 立替の状態: 原本がそろわなければ原本待ち、確定がなければ確認待ち、そろえば請求できる */
function stateOf(p: Person): State {
  const paperMissing = (p.receipts ?? []).some(
    (r) => r.originalKind === 'paper' && !r.paperReceived,
  );
  if (paperMissing) return 'paper';
  if (p.confirmedYen === 0) return 'waiting';
  return 'ready';
}

/** 状態の色（スマホの印）。ready は緑、waiting は灰、paper は黄 */
const STATE_TONE: Record<State, string> = {
  ready: 'bg-emerald-100 text-emerald-800',
  waiting: 'bg-muted text-muted-foreground',
  paper: 'bg-amber-100 text-amber-800',
};

const STATE_LABEL: Record<State, string> = {
  paper: T.advStatePaper,
  waiting: T.advStateWaiting,
  ready: T.advStateReady,
};

/** 立替: 立て替えた人ごとに、件数・合計・原本・状態を出す。右で1人を選ぶと、その人の領収書が出る */
export function AccountingAdvances() {
  const { advances } = useLoaderData<AccountingAdvancesData>();
  const navigate = useNavigate();
  const items = advances.items;
  const [selectedId, setSelectedId] = useState<string | null>(items[0]?.payerPersonId ?? null);
  const selected = items.find((p) => p.payerPersonId === selectedId) ?? items[0];
  const total = items.reduce((n, p) => n + p.confirmedYen + p.waitingYen, 0);

  return (
    <Page width="wide">
      <PageHeader
        title={T.advancesTitle}
        intro={T.advancesSummary(yen(total), items.length)}
        actions={
          <div className="hidden md:block">
            <Button disabled>{T.advSelectReceipts}</Button>
          </div>
        }
      />
      <div role="tablist" className="mb-4 flex gap-6 border-b text-sm">
        <span
          role="tab"
          aria-selected
          className="border-foreground -mb-px border-b-2 pb-2 font-medium"
        >
          {T.advTabAdvance} {items.length}
        </span>
        <span className="text-muted-foreground pb-2">{T.advTabInvoice}</span>
        <button
          type="button"
          className="text-muted-foreground pb-2"
          onClick={() => void navigate('/accounting/cash-funds')}
        >
          {T.advTabCashFund}
        </button>
      </div>
      {items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{T.advancesEmpty}</p>
      ) : (
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)] lg:items-start">
          {/* スマホ: 1人1行のカード（押すと、その人の領収書を見る） */}
          <div className="grid gap-3 md:hidden">
            <div>
              <p className="text-muted-foreground text-sm">{T.advancesSummaryLabel}</p>
              <p className="text-2xl font-semibold">
                {T.receiptAmountValue(yen(total))}
                <span className="text-muted-foreground ml-2 text-sm font-normal">
                  {T.advancesPeople(items.length)}
                </span>
              </p>
            </div>
          </div>
          <ul className="divide-y overflow-hidden rounded-xl border bg-card md:hidden">
            {items.map((p) => {
              const st = stateOf(p);
              const paper = (p.receipts ?? []).filter((r) => r.originalKind === 'paper');
              const received = paper.filter((r) => r.paperReceived).length;
              return (
                <li key={p.payerPersonId}>
                  <button
                    type="button"
                    className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left"
                    onClick={() => setSelectedId(p.payerPersonId)}
                  >
                    <span className="min-w-0">
                      <span className="block font-medium">{p.payerName}</span>
                      <span className="text-muted-foreground block text-sm">
                        {T.advCountSuffix(p.receiptCount)}・
                        {paper.length > 0
                          ? `${T.advancesPaper} ${received}／${paper.length}`
                          : T.advNoPaper}
                      </span>
                      <span
                        className={`mt-1 inline-block rounded-full px-2 py-0.5 text-xs font-medium ${STATE_TONE[st]}`}
                      >
                        {STATE_LABEL[st]}
                      </span>
                    </span>
                    <span className="flex shrink-0 items-center gap-2">
                      <span className="text-right font-medium">
                        {T.receiptAmountValue(yen(p.confirmedYen + p.waitingYen))}
                      </span>
                      <ChevronRight aria-hidden className="text-muted-foreground size-4" />
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
          <div className="grid gap-4 md:hidden">
            <Button disabled className="w-full">
              {T.advSelectReceipts}
            </Button>
          </div>
          <Card className="hidden md:block">
            <CardContent className="p-0">
              <table className="w-full text-sm">
                <thead className="text-muted-foreground text-left text-xs">
                  <tr className="border-b">
                    <th className="px-4 py-3 font-normal">{T.advancesPerson}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.advancesCount}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.advancesTotal}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.advancesPaper}</th>
                    <th className="px-4 py-3 font-normal">{T.advancesState}</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((p) => {
                    const paper = (p.receipts ?? []).filter((r) => r.originalKind === 'paper');
                    const received = paper.filter((r) => r.paperReceived).length;
                    const active = p.payerPersonId === selected?.payerPersonId;
                    const st = stateOf(p);
                    return (
                      <tr
                        key={p.payerPersonId}
                        aria-selected={active}
                        className={`cursor-pointer border-b last:border-0 ${active ? 'bg-muted' : 'hover:bg-muted/50'}`}
                        onClick={() => setSelectedId(p.payerPersonId)}
                      >
                        <td className="px-4 py-3 font-medium">{p.payerName}</td>
                        <td className="px-2 py-3 text-right">{p.receiptCount}</td>
                        <td className="px-2 py-3 text-right font-medium">
                          {T.receiptAmountValue(yen(p.confirmedYen + p.waitingYen))}
                        </td>
                        <td className="px-2 py-3 text-right">
                          {paper.length > 0 ? `${received}／${paper.length}` : '—'}
                        </td>
                        <td className="px-4 py-3">{STATE_LABEL[st]}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </CardContent>
          </Card>
          {selected && (
            <Card className="hidden lg:block">
              <CardHeader>
                <CardTitle>{selected.payerName}</CardTitle>
              </CardHeader>
              <CardContent className="grid gap-4">
                <p className="text-2xl font-semibold">
                  {T.receiptAmountValue(yen(selected.confirmedYen + selected.waitingYen))}
                  <span className="text-muted-foreground ml-2 text-sm font-normal">
                    {T.advCountSuffix(selected.receiptCount)}
                  </span>
                </p>
                <ul className="grid gap-1 text-sm">
                  <li>
                    {(selected.receipts ?? []).some(
                      (r) => r.originalKind === 'paper' && !r.paperReceived,
                    )
                      ? T.advCheckPaperNo
                      : T.advCheckPaperOk}
                  </li>
                </ul>
                <ul className="divide-y rounded-lg border">
                  {(selected.receipts ?? []).map((r) => (
                    <li
                      key={r.id}
                      className="flex items-center justify-between gap-3 px-3 py-2 text-sm"
                    >
                      <span className="min-w-0">
                        <span className="text-muted-foreground mr-2">
                          {r.receiptNo != null ? `No.${r.receiptNo}` : T.advPendingNo}
                        </span>
                        {r.payee || '—'}
                        <span className="text-muted-foreground ml-2 text-xs">
                          {r.purchasedOn ?? ''}
                        </span>
                      </span>
                      <span className="shrink-0 font-medium">
                        {T.receiptAmountValue(yen(r.amountYen))}
                      </span>
                    </li>
                  ))}
                </ul>
                <Button disabled>{T.advSelectOne(selected.receiptCount)}</Button>
              </CardContent>
            </Card>
          )}
        </div>
      )}
    </Page>
  );
}
