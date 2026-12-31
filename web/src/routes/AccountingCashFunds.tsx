import { useState, type FormEvent } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';
import { Button, Card, CardContent, CardHeader, CardTitle, Input, Label, toast } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { cashFundApi, yen, type AccountingBudget, type AccountingCashFundList } from '@/lib/accounting';
import { YokarikinFormDialog, type YokarikinFormKind } from '@/components/YokarikinFormDialog';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;
const selectClass = 'border-input bg-background h-9 w-full rounded-md border px-3 text-sm';

export type AccountingCashFundsData = { fiscalYear: FiscalYearRef; cash: AccountingCashFundList; budget: AccountingBudget };
type CashItem = AccountingCashFundList['items'][number];

const today = () => new Date().toISOString().slice(0, 10);

/** 後援会の現金: 部署を選ぶと詳細（受け取った・使った・戻す額）。精算は戻す日を決めて1回だけ */
export function AccountingCashFunds() {
  const { fiscalYear, cash, budget } = useLoaderData<AccountingCashFundsData>();
  const { revalidate } = useRevalidator();
  const navigate = useNavigate();
  const { run, pending, error } = useAction();
  const items = cash.items;
  const [selectedId, setSelectedId] = useState<string | null>(items[0]?.deptId ?? null);
  const selected: CashItem | undefined = items.find((d) => d.deptId === selectedId) ?? items[0];
  const [showRecord, setShowRecord] = useState(false);
  const [formKind, setFormKind] = useState<YokarikinFormKind | null>(null);
  const [deptId, setDeptId] = useState('');
  const [amount, setAmount] = useState('');
  const [date, setDate] = useState('');
  const [settleDate, setSettleDate] = useState(today());

  // 記録できる部署は、予算の部署の一覧から
  const deptOptions = Array.from(
    new Map(budget.sources.flatMap((s) => s.departments.map((d) => [d.deptId, d.deptName] as const))).entries(),
  );
  const canSave = !pending && deptId !== '' && Number(amount) > 0 && date !== '';

  const record = (e: FormEvent) => {
    e.preventDefault();
    if (!canSave) return;
    void run(() => cashFundApi.record(fiscalYear.id, { deptId, amountYen: Number(amount), receivedOn: date }), {
      onSuccess: () => {
        toast.success(T.cashSaved);
        setAmount('');
        setShowRecord(false);
        void revalidate();
      },
    });
  };

  const settle = () => {
    if (!selected || pending || selected.settled) return;
    void run(() => cashFundApi.settle(fiscalYear.id, selected.deptId, settleDate), {
      onSuccess: () => {
        toast.success(T.cashSettleDone);
        void revalidate();
      },
    });
  };

  const stateLabel = (d: CashItem) => (d.settled ? T.cashSettledState : d.remainingYen > 0 ? T.cashInUse : T.cashDone);
  const overUsed = selected !== undefined && !selected.settled && selected.usedYen > selected.receivedYen;

  // 詳細（PC は右の欄、スマホは一覧の下）
  const detail = (d: CashItem) => (
    <Card>
      <CardHeader><CardTitle>{d.deptName}</CardTitle></CardHeader>
      <CardContent className="grid gap-4">
        <dl className="grid grid-cols-[1fr_auto] gap-y-2 text-sm">
          <dt>{T.cashReceived}</dt>
          <dd>{T.receiptAmountValue(yen(d.receivedYen))}</dd>
          <dt>{T.cashUsed}</dt>
          <dd>{T.receiptAmountValue(yen(d.usedYen))}</dd>
        </dl>
        {/* 預り金の様式: 様式1（振替依頼書）と様式2（この部署の支出依頼書）は、出す前に確かめて直す。様式3 は請求書払いの一覧から */}
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-3 rounded-md border px-3 py-2 text-sm">
            <span>{T.cashFormNo(1)}</span>
            <Button variant="outline" size="sm" onClick={() => setFormKind('transfer')}>{T.yfOpen}</Button>
          </div>
          <div className="flex items-center justify-between gap-3 rounded-md border px-3 py-2 text-sm">
            <span>{T.cashFormNo(2)}</span>
            <Button variant="outline" size="sm" onClick={() => setFormKind('cashfund')}>{T.yfOpen}</Button>
          </div>
        </div>
        {formKind && (
          <YokarikinFormDialog
            kind={formKind}
            fiscalYearId={fiscalYear.id}
            deptId={d.deptId}
            receivedYen={d.receivedYen}
            open
            onOpenChange={(open) => !open && setFormKind(null)}
          />
        )}
        {d.settled ? (
          <div className="grid gap-2 border-t pt-3 text-sm">
            <div className="flex items-baseline justify-between">
              <span className="font-medium">{T.cashReturnedLabel}</span>
              <span className="text-2xl font-semibold">{T.receiptAmountValue(yen(d.returnedYen ?? 0))}</span>
            </div>
            <p className="text-muted-foreground">{T.cashSettledOn}: {d.returnedOn}</p>
          </div>
        ) : (
          <div className="grid gap-3 border-t pt-3">
            <div className="flex items-baseline justify-between">
              <span className="font-medium">{T.cashReturnTo}</span>
              <span className="text-2xl font-semibold">{T.receiptAmountValue(yen(d.remainingYen))}</span>
            </div>
            {overUsed ? (
              <p className="text-sm text-red-700">{T.cashOverUsedNote}</p>
            ) : (
              <>
                <p className="text-muted-foreground text-xs">{T.cashSettleHint}</p>
                <div className="grid gap-1.5">
                  <Label htmlFor="cf-settle-date">{T.cashSettleDate}</Label>
                  <Input id="cf-settle-date" type="date" value={settleDate} onChange={(e) => setSettleDate(e.target.value)} />
                </div>
                <Button onClick={settle} disabled={pending || settleDate === ''}>{T.cashSettle}</Button>
              </>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );

  return (
    <Page width="wide">
      <PageHeader title={T.cashTitle} intro={T.cashIntro} />
      <div role="tablist" className="mb-4 flex gap-6 border-b text-sm">
        <button type="button" className="text-muted-foreground pb-2" onClick={() => void navigate('/accounting/advances')}>{T.advTabAdvance}</button>
        <span className="text-muted-foreground pb-2">{T.advTabInvoice}</span>
        <span role="tab" aria-selected className="border-foreground -mb-px border-b-2 pb-2 font-medium">{T.advTabCashFund}</span>
      </div>

      <div className="mb-4 flex justify-end">
        <Button onClick={() => setShowRecord((v) => !v)} aria-expanded={showRecord}>
          {showRecord ? T.cashHideRecord : T.cashShowRecord}
        </Button>
      </div>
      {showRecord && (
        <Card className="mb-6">
          <CardHeader><CardTitle>{T.cashRecord}</CardTitle></CardHeader>
          <CardContent>
            <form className="grid gap-4 sm:grid-cols-4" onSubmit={record}>
              <div className="grid gap-1.5">
                <Label htmlFor="cf-dept">{T.cashDept}</Label>
                <select id="cf-dept" className={selectClass} value={deptId} onChange={(e) => setDeptId(e.target.value)}>
                  <option value="">—</option>
                  {deptOptions.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
                </select>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="cf-amount">{T.cashAmount}</Label>
                <Input id="cf-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value.replace(/[^0-9]/g, ''))} />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="cf-date">{T.cashDate}</Label>
                <Input id="cf-date" type="date" value={date} onChange={(e) => setDate(e.target.value)} />
              </div>
              <div className="flex items-end">
                <Button type="submit" disabled={!canSave}>{T.cashSave}</Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}
      {error && <div className="mb-4"><ErrorAlert>{error}</ErrorAlert></div>}

      {items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{T.cashEmpty}</p>
      ) : (
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)] lg:items-start">
          {/* スマホ: 部署ごとの行。押すと下に詳細 */}
          <ul className="divide-y overflow-hidden rounded-xl border bg-card md:hidden">
            {items.map((d) => (
              <li key={d.deptId}>
                <button type="button" className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left" aria-pressed={d.deptId === selected?.deptId} onClick={() => setSelectedId(d.deptId)}>
                  <span className="min-w-0">
                    <span className="block font-medium">{d.deptName}</span>
                    <span className="text-muted-foreground block text-sm">{T.cashReceived} {yen(d.receivedYen)}・{T.cashUsed} {yen(d.usedYen)}</span>
                    <span className={`mt-1 inline-block rounded-full px-2 py-0.5 text-xs ${d.remainingYen > 0 ? 'bg-emerald-50 text-emerald-700' : 'bg-muted text-muted-foreground'}`}>{stateLabel(d)}</span>
                  </span>
                  <span className="flex shrink-0 items-center gap-2">
                    <span className="text-right font-medium">{T.receiptAmountValue(yen(d.remainingYen))}</span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
          {selected && <div className="md:hidden">{detail(selected)}</div>}

          {/* PC: 表と詳細の欄 */}
          <Card className="hidden md:block">
            <CardContent className="p-0">
              <table className="w-full text-sm">
                <thead className="text-muted-foreground text-left text-xs">
                  <tr className="border-b">
                    <th className="px-4 py-3 font-normal">{T.cashDept}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.cashReceived}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.cashUsed}</th>
                    <th className="px-2 py-3 text-right font-normal">{T.cashRemaining}</th>
                    <th className="px-4 py-3 font-normal">{T.cashState}</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((d) => (
                    <tr key={d.deptId} className={`cursor-pointer border-b last:border-0 ${d.deptId === selected?.deptId ? 'bg-muted' : 'hover:bg-muted/50'}`} onClick={() => setSelectedId(d.deptId)}>
                      <td className="px-4 py-3 font-medium">{d.deptName}</td>
                      <td className="px-2 py-3 text-right">{yen(d.receivedYen)}</td>
                      <td className="px-2 py-3 text-right">{yen(d.usedYen)}</td>
                      <td className="px-2 py-3 text-right font-medium">{yen(d.remainingYen)}</td>
                      <td className="px-4 py-3">{stateLabel(d)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </CardContent>
          </Card>
          {selected && <div className="hidden md:block lg:col-start-2">{detail(selected)}</div>}
        </div>
      )}
    </Page>
  );
}
