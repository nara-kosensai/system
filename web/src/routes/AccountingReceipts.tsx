import { useMemo, useState } from 'react';
import { Link, useLoaderData, useNavigate } from 'react-router';
import { Alert, AlertDescription, Button, Input } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { Empty, Page, PageHeader } from '@/components/Page';
import {
  sourceName,
  yen,
  type AccountingMe,
  type AccountingReceipt,
  type AccountingReceiptList,
} from '@/lib/accounting';

const T = TEXTS.accounting;
const selectClass = 'border-input bg-background h-9 rounded-md border px-2 text-sm';

export type AccountingReceiptsData = {
  fiscalYear: { id: string; name: string };
  receipts: AccountingReceiptList;
  access: AccountingMe;
};

/** 一覧の状態。下書き＝まだ金額も明細もない、確認待ち＝入れて会計に出した、差し戻し、確定 */
type Status = 'draft' | 'waiting' | 'returned' | 'confirmed';
type Tab = 'all' | Status;

function statusOf(r: AccountingReceipt): Status {
  if (r.status === 'confirmed') return 'confirmed';
  if (r.status === 'returned') return 'returned';
  return r.status === 'submitted' ? 'waiting' : 'draft';
}

const STATUS_LABEL: Record<Status, string> = {
  draft: T.receiptTabDraftOnly,
  waiting: T.receiptTabWaiting,
  returned: T.receiptTabReturned,
  confirmed: T.receiptTabConfirmed,
};

/** 状態の色つきの印（色だけに頼らず、文字も出す） */
const STATUS_MARK: Record<Status, string> = {
  draft: 'bg-muted-foreground/40',
  waiting: 'bg-amber-500',
  returned: 'bg-red-500',
  confirmed: 'bg-emerald-600',
};

/** 原本の状態（紙は受け取ったかで分ける。PDF はそのまま） */
function originalLabel(r: AccountingReceipt): string {
  if (r.originalKind === 'pdf') return T.receiptOriginalPdfShort;
  return r.paperReceived ? T.receiptOriginalReceived : T.receiptOriginalNotReceived;
}

/** 領収書の一覧（見える範囲だけ）。下線のタブで状態を選び、部署・財源・人で絞る。行を開くと内容・会計の確認へ */
export function AccountingReceipts() {
  const { receipts, access } = useLoaderData<AccountingReceiptsData>();
  const navigate = useNavigate();
  const [tab, setTab] = useState<Tab>('all');
  const [q, setQ] = useState('');
  const [dept, setDept] = useState('');
  const [source, setSource] = useState('');
  const [person, setPerson] = useState('');

  const counts = useMemo(() => {
    const c: Record<Status, number> = { draft: 0, waiting: 0, returned: 0, confirmed: 0 };
    for (const r of receipts.items) c[statusOf(r)] += 1;
    return c;
  }, [receipts.items]);

  const depts = useMemo(() => [...new Map(receipts.items.map((r) => [r.deptId, r.deptName])).entries()], [receipts.items]);
  const persons = useMemo(() => [...new Map(receipts.items.map((r) => [r.payerPersonId, r.payerName])).entries()], [receipts.items]);

  const rows = useMemo(() => {
    const needle = q.trim();
    return receipts.items.filter((r) => {
      if (tab !== 'all' && statusOf(r) !== tab) return false;
      if (dept && r.deptId !== dept) return false;
      if (source && r.source !== source) return false;
      if (person && r.payerPersonId !== person) return false;
      if (needle === '') return true;
      return `${r.payee} ${r.deptName} ${r.payerName}`.includes(needle);
    });
  }, [receipts.items, tab, q, dept, source, person]);

  const tabs: { id: Tab; label: string; count: number }[] = [
    { id: 'all', label: T.receiptFilterAll, count: receipts.items.length },
    { id: 'draft', label: T.receiptTabDraftOnly, count: counts.draft },
    { id: 'waiting', label: T.receiptTabWaiting, count: counts.waiting },
    { id: 'returned', label: T.receiptTabReturned, count: counts.returned },
    { id: 'confirmed', label: T.receiptTabConfirmed, count: counts.confirmed },
  ];

  return (
    <Page width="wide">
      <PageHeader
        title={T.receiptsTitle}
        intro={counts.waiting > 0 ? T.receiptPendingCount(counts.waiting) : T.receiptsIntro}
        refresh
        refreshSmall
        actions={<Button onClick={() => void navigate('/accounting/receipts/new')}>{T.receiptNew}</Button>}
      />
      <Alert variant="info" role="status" className="mb-4">
        <AlertDescription>
          {T.mcpBanner}
          <Link to="/accounting/receipts/mcp" className="ml-1 font-medium underline">
            {T.mcpBannerLink}
          </Link>
        </AlertDescription>
      </Alert>
      <div role="tablist" className="flex flex-wrap gap-x-5 gap-y-1 border-b text-sm">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            onClick={() => setTab(t.id)}
            className={`-mb-px border-b-2 px-1 pb-2 ${tab === t.id ? 'border-primary font-medium' : 'text-muted-foreground border-transparent'}`}
          >
            {t.label} {t.count}
          </button>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <select aria-label={T.receiptFilterDept} className={selectClass} value={dept} onChange={(e) => setDept(e.target.value)}>
          <option value="">{`${T.receiptFilterDept}: ${T.receiptFilterAll}`}</option>
          {depts.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </select>
        <select aria-label={T.receiptFilterSource} className={selectClass} value={source} onChange={(e) => setSource(e.target.value)}>
          <option value="">{`${T.receiptFilterSource}: ${T.receiptFilterAll}`}</option>
          {access.sources.map((s) => (
            <option key={s.source} value={s.source}>
              {s.name}
            </option>
          ))}
        </select>
        <select aria-label={T.receiptFilterPerson} className={selectClass} value={person} onChange={(e) => setPerson(e.target.value)}>
          <option value="">{`${T.receiptFilterPerson}: ${T.receiptFilterAll}`}</option>
          {persons.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </select>
        <Input className="ml-auto w-64 max-w-full" value={q} onChange={(e) => setQ(e.target.value)} placeholder={T.receiptSearch} aria-label={T.receiptSearch} />
      </div>
      <div className="grid gap-4">
        {rows.length === 0 ? (
          <Empty>{receipts.items.length === 0 ? T.receiptEmpty : T.receiptEmptyFiltered}</Empty>
        ) : (
          <div className="overflow-x-auto rounded-lg border">
            <div className="text-muted-foreground hidden gap-3 border-b px-4 py-2 text-xs md:grid md:grid-cols-[4rem_1.6fr_1.4fr_1fr_6rem_7rem_7rem]">
              <span>{T.receiptColNo}</span>
              <span>{T.receiptColPayee}</span>
              <span>{T.receiptColDept}</span>
              <span>{T.receiptColPayer}</span>
              <span>{T.receiptColOriginal}</span>
              <span className="md:text-right">{T.receiptColAmount}</span>
              <span>{T.receiptColStatus}</span>
            </div>
            <ul className="divide-y">
              {rows.map((r) => {
                const s = statusOf(r);
                return (
                  <li key={r.id}>
                    <button
                      type="button"
                      onClick={() => void navigate(`/accounting/receipts/${r.id}`)}
                      className="hover:bg-muted/50 grid w-full gap-2 px-4 py-3 text-left text-sm md:grid-cols-[4rem_1.6fr_1.4fr_1fr_6rem_7rem_7rem] md:items-center"
                    >
                      <span className="text-muted-foreground">{r.receiptNo != null ? `${r.receiptNo}` : '—'}</span>
                      <span className="min-w-0 font-medium">{r.payee || '—'}</span>
                      <span className="min-w-0">
                        {r.deptName}
                        <span className="text-muted-foreground block text-xs">
                          {sourceName(access.sources, r.source)}
                        </span>
                      </span>
                      <span className="min-w-0 truncate">{r.payerName}</span>
                      <span className="text-muted-foreground">{originalLabel(r)}</span>
                      <span className="font-medium md:text-right">{T.receiptAmountValue(yen(r.amountYen))}</span>
                      <span className="flex items-center gap-2 text-xs">
                        <span aria-hidden className={`size-2.5 rounded-full ${STATUS_MARK[s]}`} />
                        {STATUS_LABEL[s]}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </Page>
  );
}
