import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import {
  accountingApi,
  sourceName,
  yen,
  type AccountingBudget,
  type AccountingDeptBudget,
  type AccountingMe,
  type AccountingSource,
  type AccountingSourceBudget,
  type AccountingTransferRequestItem,
  type AccountingTransferRequestList,
} from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';
import { Button, Input, Label, Tabs, TabsList, TabsTrigger, UsageBar } from '@kosensai/ui';
import { ChevronRight } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';

const T = TEXTS.accounting;

export type AccountingBudgetData = {
  fiscalYear: FiscalYearRef;
  budget: AccountingBudget;
  access: AccountingMe;
  requests: AccountingTransferRequestList | null;
};

/** 予算（計画書「予算の管理」）。財源ごとに、部署の割当・融通・使った額・見込み・残り。会計の担当・委員長・管理者は全部、部長は自分の部署だけ */
export function AccountingBudget() {
  const { fiscalYear, budget, access, requests } = useLoaderData<AccountingBudgetData>();
  const navigate = useNavigate();
  const [source, setSource] = useState<AccountingSource>('committee_fee');
  const [requestOpen, setRequestOpen] = useState(false);
  const [requestsOpen, setRequestsOpen] = useState(false);
  const openRequests = (requests?.items ?? []).filter((r) => r.status === 'open');
  // 動かす操作は、会計の担当・管理者だけ（部長や委員長は見るだけ。サーバーも確かめる）
  const canManage = access.canManage;
  const current = budget.sources.find((s) => s.source === source) ?? budget.sources[0];
  // 財源の名前は /accounting/me の sources から出す（見つからない財源は「不明な財源」）
  const label = (id: string) => sourceName(access.sources, id);
  // まだ一つも総額を決めていない（全部 0）ときは、設定を目立たせる
  const allZero = budget.sources.every((s) => (s.totalYen ?? 0) === 0);

  return (
    <Page width="wide">
      <PageHeader
        title={T.title}
        intro={T.intro(fiscalYear.name)}
        refresh
        refreshSmall
        actions={
          // 会計の担当・管理者は、年度の初めの設定と決算を「年度の作業」から開く（上には置かない）
          !canManage && current && access.canView ? (
            <Button variant="outline" onClick={() => setRequestOpen((v) => !v)} aria-expanded={requestOpen}>
              {T.requestNew}
            </Button>
          ) : undefined
        }
      />
      {canManage && allZero && (
        <p className="text-muted-foreground text-sm">{T.setTotalsFirst}</p>
      )}
      {canManage && openRequests.length > 0 && (
        <div className="mb-4 flex items-center justify-between gap-3 rounded-lg border border-blue-200 bg-blue-50 p-4">
          <span className="font-medium text-blue-900">{T.requestBanner(openRequests.length)}</span>
          <Button variant="outline" onClick={() => setRequestsOpen((v) => !v)} aria-expanded={requestsOpen}>
            {T.requestConfirm}
          </Button>
        </div>
      )}
      {requestsOpen && requests && (
        <RequestList fiscalYearId={fiscalYear.id} items={requests.items} label={label} />
      )}
      {requestOpen && requests && (
        <RequestForm
          fiscalYearId={fiscalYear.id}
          source={current?.source ?? 'committee_fee'}
          departments={requests.departments}
          toDepartments={current?.departments ?? []}
          onDone={() => setRequestOpen(false)}
        />
      )}
      <div className="md:hidden">
        {/* 財源が増えても崩れないように、横にスクロールできる */}
        <Tabs value={source} onValueChange={setSource}>
          <TabsList className="flex w-full justify-start overflow-x-auto">
            {budget.sources.map((s) => (
              <TabsTrigger key={s.source} value={s.source} className="shrink-0">
                {label(s.source)}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </div>
      <div className="hidden gap-3 md:grid md:grid-cols-[repeat(auto-fill,minmax(15rem,1fr))]">
        {budget.sources.map((s) => (
          <SourceCard
            key={s.source}
            source={s}
            name={label(s.source)}
            selected={s.source === source}
            onSelect={() => setSource(s.source)}
          />
        ))}
      </div>
      {current && (
        <Section
          title={label(current.source)}
          aside={<span className="text-muted-foreground text-sm">{T.sourceNote}</span>}
        >
          <div className="md:hidden">
            <SourceSummary source={current} />
          </div>
          <div className="hidden md:block">
            <DeptTable source={current} />
          </div>
          <div className="md:hidden">
            <DeptList source={current} />
          </div>
        </Section>
      )}
      <History fiscalYearId={fiscalYear.id} budget={budget} canManage={canManage} label={label} />
      {canManage && (
        // 年に一度程度の作業。奥の画面へ（予算の設定・決算）
        <Section title={T.yearWork}>
          <ul className="divide-y rounded-lg border">
            <li>
              <button
                type="button"
                onClick={() => void navigate('/accounting/budget/settings')}
                className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/50"
              >
                <span className="grid gap-0.5">
                  <span className="font-medium">{T.settingsOpen}</span>
                  <span className="text-muted-foreground text-xs">{T.settingsRowDesc}</span>
                </span>
                <ChevronRight className="text-muted-foreground size-4" aria-hidden />
              </button>
            </li>
            <li>
              <button
                type="button"
                onClick={() => void navigate('/accounting/closing')}
                className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left hover:bg-muted/50"
              >
                <span className="grid gap-0.5">
                  <span className="font-medium">{TEXTS.accounting.clTitle}</span>
                  <span className="text-muted-foreground text-xs">{TEXTS.accounting.clIntro}</span>
                </span>
                <ChevronRight className="text-muted-foreground size-4" aria-hidden />
              </button>
            </li>
          </ul>
        </Section>
      )}
    </Page>
  );
}

function SourceCard({
  source,
  name,
  selected,
  onSelect,
}: {
  source: AccountingSourceBudget;
  name: string;
  selected: boolean;
  onSelect: () => void;
}) {
  // 部長には総額と未割当が返らない（null）。そのときは部署の合計で出す
  const total = source.totalYen ?? source.departments.reduce((n, d) => n + d.allocatedYen, 0);
  const spent = source.departments.reduce((n, d) => n + d.spentYen, 0);
  const pending = source.departments.reduce((n, d) => n + d.pendingYen, 0);
  // 未割当（どの部署にも配っていない分）も残りに含める
  const remaining = source.departments.reduce((n, d) => n + d.remainingYen, 0) + (source.unallocatedYen ?? 0);
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={selected}
      className={`rounded-lg border bg-card p-4 text-left ${selected ? 'border-foreground' : 'border-border'}`}
    >
      <div className="flex items-baseline justify-between">
        <span className="font-medium">{name}</span>
        {pending > 0 && <span className="text-xs text-amber-700">{T.pending(yen(pending))}</span>}
      </div>
      <div className="mt-2 text-sm">
        {T.remaining} <span className="text-2xl font-semibold tabular-nums">{yen(remaining)}</span> {T.yenUnit}
      </div>
      <UsageBar className="mt-3" total={total} segments={[{ value: spent, tone: 'used' }, { value: pending, tone: 'pending' }]} />
      <div className="text-muted-foreground mt-2 text-xs">
        {T.budgetAndSpent(yen(total), yen(spent))}
      </div>
    </button>
  );
}

/** スマホ用の財源の要約（残り・使った額・見込み）。デザインのスマホの財源タブの下 */
function SourceSummary({ source }: { source: AccountingSourceBudget }) {
  const total = source.totalYen ?? source.departments.reduce((n, d) => n + d.allocatedYen, 0);
  const spent = source.departments.reduce((n, d) => n + d.spentYen, 0);
  const pending = source.departments.reduce((n, d) => n + d.pendingYen, 0);
  const remaining = source.departments.reduce((n, d) => n + d.remainingYen, 0) + (source.unallocatedYen ?? 0);
  return (
    <div className="mb-4">
      <div className="text-sm">
        {T.remaining} <span className="text-2xl font-semibold tabular-nums">{yen(remaining)}</span> {T.yenUnit}
      </div>
      <UsageBar className="mt-3" total={total} segments={[{ value: spent, tone: 'used' }, { value: pending, tone: 'pending' }]} />
      <div className="text-muted-foreground mt-2 text-xs tabular-nums">
        {T.spentAndPending(yen(spent), yen(pending))}
      </div>
    </div>
  );
}

/** 部署の使用の帯（使った額・見込み）と、見込みで不足の印。割当の額（割当＋融通）に対して出す */
function DeptUsage({ d }: { d: AccountingDeptBudget }) {
  const budget = Math.max(0, d.allocatedYen + d.transferYen);
  const short = d.pendingYen > d.remainingYen;
  return (
    <div className="mt-1.5 grid gap-1">
      <UsageBar total={budget} segments={[{ value: d.spentYen, tone: 'used' }, { value: d.pendingYen, tone: 'pending' }]} />
      {short && <span className="text-xs font-medium text-amber-700">{T.shortage}</span>}
    </div>
  );
}

/** スマホ用の一覧（部署ごとに、残りと内訳を一行ずつ）。デザインのスマホの並び */
export function DeptList({ source, onAllocate }: { source: AccountingSourceBudget; onAllocate?: () => void }) {
  const unalloc = source.unallocatedYen ?? null;
  const signed = (n: number) => (n > 0 ? `+${yen(n)}` : n < 0 ? `−${yen(-n)}` : '0');
  return (
    <ul className="divide-y rounded-lg border">
      {source.departments.map((d) => (
        <li key={d.deptId} className="px-4 py-3">
          <div className="flex items-baseline justify-between">
            <span className="font-medium">{d.deptName}</span>
            <span className="text-lg font-semibold tabular-nums">{yen(d.remainingYen)}</span>
          </div>
          <div className="text-muted-foreground mt-1 text-xs tabular-nums">
            {T.lineOf(yen(d.allocatedYen), signed(d.transferYen), yen(d.pendingYen))}
          </div>
          <DeptUsage d={d} />
        </li>
      ))}
      {unalloc !== null && (
        <li className="flex items-center justify-between gap-3 px-4 py-3">
          <span className="font-medium">{T.unallocated}</span>
          <span className="flex items-center gap-3">
            <span className="text-lg font-semibold tabular-nums">{yen(unalloc)}</span>
            {onAllocate && (
              <Button size="sm" variant="outline" onClick={onAllocate}>
                {T.allocate}
              </Button>
            )}
          </span>
        </li>
      )}
    </ul>
  );
}

/** 部署の表（PC）。未割当の行に「配る」を出す（動かせる人だけ） */
export function DeptTable({ source, onAllocate }: { source: AccountingSourceBudget; onAllocate?: () => void }) {
  const rows = source.departments;
  const sum = (f: (d: AccountingDeptBudget) => number) => rows.reduce((n, d) => n + f(d), 0);
  const allocTotal = sum((d) => d.allocatedYen);
  const remainTotal = sum((d) => d.remainingYen);
  const unalloc = source.unallocatedYen ?? null;
  return (
    <table className="w-full text-sm">
      <thead className="text-muted-foreground text-left text-xs">
        <tr>
          <th className="px-3 py-2 font-normal">{T.colDept}</th>
          <th className="px-3 py-2 text-right font-normal">{T.colAllocated}</th>
          <th className="px-3 py-2 text-right font-normal">{T.colTransfer}</th>
          <th className="px-3 py-2 text-right font-normal">{T.colSpent}</th>
          <th className="px-3 py-2 text-right font-normal">{T.colPending}</th>
          <th className="px-3 py-2 text-right font-normal">{T.colRemaining}</th>
        </tr>
      </thead>
      <tbody>
        {rows.length === 0 && (
          <tr>
            <td colSpan={6} className="px-3 py-6">
              <Empty>{T.noAllocation}</Empty>
            </td>
          </tr>
        )}
        {rows.map((d) => (
          <tr key={d.deptId} className="border-t align-top">
            <td className="px-3 py-3">
              <span className="font-medium">{d.deptName}</span>
              <DeptUsage d={d} />
            </td>
            <td className="px-3 py-3 text-right tabular-nums">{yen(d.allocatedYen)}</td>
            <td className="px-3 py-3 text-right tabular-nums">
              {d.transferYen > 0 ? `+${yen(d.transferYen)}` : d.transferYen < 0 ? `−${yen(-d.transferYen)}` : '0'}
            </td>
            <td className="px-3 py-3 text-right tabular-nums">{yen(d.spentYen)}</td>
            <td className="px-3 py-3 text-right tabular-nums">{d.pendingYen > 0 ? yen(d.pendingYen) : '0'}</td>
            <td className="px-3 py-3 text-right font-semibold tabular-nums">{yen(d.remainingYen)}</td>
          </tr>
        ))}
        {unalloc !== null && (
          <tr className="border-t">
            <td className="px-3 py-3 font-medium">
              <span className="flex items-center gap-2">
                {T.unallocated}
                {onAllocate && (
                  <Button size="sm" variant="outline" onClick={onAllocate}>
                    {T.allocate}
                  </Button>
                )}
              </span>
            </td>
            <td className="px-3 py-3 text-right tabular-nums">{yen(unalloc)}</td>
            <td className="px-3 py-3 text-right tabular-nums">0</td>
            <td className="px-3 py-3 text-right tabular-nums">0</td>
            <td className="px-3 py-3 text-right tabular-nums">0</td>
            <td className="px-3 py-3 text-right font-semibold tabular-nums">{yen(unalloc)}</td>
          </tr>
        )}
      </tbody>
      <tfoot>
        <tr className="border-t font-semibold">
          <td className="px-3 py-3">{T.totalRow}</td>
          <td className="px-3 py-3 text-right tabular-nums">{yen(allocTotal)}</td>
          <td className="px-3 py-3 text-right tabular-nums">{yen(sum((d) => d.transferYen))}</td>
          <td className="px-3 py-3 text-right tabular-nums">{yen(sum((d) => d.spentYen))}</td>
          <td className="px-3 py-3 text-right tabular-nums">{yen(sum((d) => d.pendingYen))}</td>
          <td className="px-3 py-3 text-right tabular-nums">{yen(remainTotal)}</td>
        </tr>
      </tfoot>
    </table>
  );
}

/** 融通の依頼の一覧（会計の担当が受けるか断る）。決まったものは、ここに残る */
function RequestList({
  fiscalYearId,
  items,
  label,
}: {
  fiscalYearId: string;
  items: AccountingTransferRequestItem[];
  label: (id: string) => string;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const decide = (id: string, accept: boolean) =>
    void run(() => (accept ? accountingApi.acceptRequest(fiscalYearId, id) : accountingApi.declineRequest(fiscalYearId, id)), {
      success: accept ? T.requestAccepted : T.requestDeclined,
      onSuccess: () => {
        void revalidate();
      },
    });
  return (
    <Section title={T.requestSection}>
      {error && <div className="mb-3"><ErrorAlert>{error}</ErrorAlert></div>}
      {items.length === 0 ? (
        <Empty>{T.requestEmpty}</Empty>
      ) : (
        <ul className="divide-y rounded-lg border">
          {items.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
              <span className="text-muted-foreground">{label(r.source)}</span>
              <span className="font-medium">{T.requestFromTo(r.toDeptName, r.fromDeptName)}</span>
              <span className="text-muted-foreground flex-1">{r.reason}</span>
              <span className="tabular-nums">{T.yenOf(yen(r.amountYen))}</span>
              {r.status === 'open' ? (
                <span className="flex gap-2">
                  <Button size="sm" disabled={pending} onClick={() => decide(r.id, true)}>{T.requestAccept}</Button>
                  <Button size="sm" variant="outline" disabled={pending} onClick={() => decide(r.id, false)}>{T.requestDecline}</Button>
                </span>
              ) : (
                <span className="text-muted-foreground text-xs">{r.status === 'accepted' ? T.requestAccepted : T.requestDeclined}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

/** 融通を頼む（受け取る側は、自分の部署だけ。出す側は、どの部署でも選べる） */
function RequestForm({
  fiscalYearId,
  source,
  departments,
  toDepartments,
  onDone,
}: {
  fiscalYearId: string;
  source: AccountingSource;
  departments: { id: string; name: string }[];
  toDepartments: AccountingDeptBudget[];
  onDone: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [from, setFrom] = useState(departments[0]?.id ?? '');
  const [to, setTo] = useState(toDepartments[0]?.deptId ?? '');
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(() => accountingApi.requestTransfer({ fiscalYearId, source, fromDeptId: from, toDeptId: to, amountYen: Number(amount), reason }), {
      success: T.requestCreated,
      onSuccess: () => {
        onDone();
        void revalidate();
      },
    });
  };

  return (
    <form onSubmit={submit} className="mt-4 grid gap-3 rounded-lg border p-4 md:grid-cols-5" aria-label={T.requestFormLabel}>
      <div className="grid gap-1.5">
        <Label htmlFor="rq-from">{T.requestFrom}</Label>
        <select id="rq-from" className="border-input h-9 rounded-md border bg-transparent px-2" value={from} onChange={(e) => setFrom(e.target.value)}>
          {departments.map((d) => (
            <option key={d.id} value={d.id}>{d.name}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="rq-to">{T.requestTo}</Label>
        <select id="rq-to" className="border-input h-9 rounded-md border bg-transparent px-2" value={to} onChange={(e) => setTo(e.target.value)}>
          {toDepartments.map((d) => (
            <option key={d.deptId} value={d.deptId}>{d.deptName}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="rq-amount">{T.amount}</Label>
        <Input id="rq-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} required />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="rq-reason">{T.reason}</Label>
        <Input id="rq-reason" value={reason} onChange={(e) => setReason(e.target.value)} />
      </div>
      <div className="flex items-end md:justify-end">
        <Button type="submit" disabled={pending || from === to}>{T.requestNew}</Button>
      </div>
      {error && <div className="md:col-span-5"><ErrorAlert>{error}</ErrorAlert></div>}
    </form>
  );
}

/** 割当を減らして未割当へ戻す（割当の編集）。使った額と融通に出した額より下には減らせない（サーバーが確かめる） */
export function ReduceForm({
  fiscalYearId,
  source,
  departments,
  onDone,
}: {
  fiscalYearId: string;
  source: AccountingSource;
  departments: AccountingDeptBudget[];
  onDone: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [dept, setDept] = useState(departments[0]?.deptId ?? '');
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(() => accountingApi.reduce({ fiscalYearId, source, deptId: dept, amountYen: Number(amount), reason }), {
      success: T.reduceDone,
      onSuccess: () => {
        onDone();
        void revalidate();
      },
    });
  };

  return (
    <form onSubmit={submit} className="mt-4 grid gap-3 rounded-lg border p-4 md:grid-cols-4" aria-label={T.reduceLabel}>
      <div className="grid gap-1.5">
        <Label htmlFor="rd-dept">{T.toDept2}</Label>
        <select id="rd-dept" className="border-input h-9 rounded-md border bg-transparent px-2" value={dept} onChange={(e) => setDept(e.target.value)}>
          {departments.map((d) => (
            <option key={d.deptId} value={d.deptId}>{d.deptName}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="rd-amount">{T.amount}</Label>
        <Input id="rd-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} required />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="rd-reason">{T.reason}</Label>
        <Input id="rd-reason" value={reason} onChange={(e) => setReason(e.target.value)} />
      </div>
      <div className="flex items-end md:justify-end">
        <Button type="submit" disabled={pending || departments.length === 0}>{T.editAllocation}</Button>
      </div>
      {error && <div className="md:col-span-4"><ErrorAlert>{error}</ErrorAlert></div>}
    </form>
  );
}

/** 未割当の分を、部署に配る（計画書「予算の管理」。未割当から部署へ割当を増やす） */
export function AllocateForm({
  fiscalYearId,
  source,
  departments,
  unallocated,
  onDone,
}: {
  fiscalYearId: string;
  source: AccountingSource;
  departments: { deptId: string; deptName: string }[];
  unallocated: number;
  onDone: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [dept, setDept] = useState(departments[0]?.deptId ?? '');
  const [amount, setAmount] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(() => accountingApi.allocate({ fiscalYearId, source, deptId: dept, amountYen: Number(amount) }), {
      success: T.allocateDone,
      onSuccess: () => {
        onDone();
        void revalidate();
      },
    });
  };

  return (
    <form onSubmit={submit} className="mt-4 grid gap-3 rounded-lg border p-4 md:grid-cols-4" aria-label={T.allocateLabel}>
      <div className="grid gap-1.5">
        <Label htmlFor="al-dept">{T.toDept2}</Label>
        <select id="al-dept" className="border-input h-9 rounded-md border bg-transparent px-2" value={dept} onChange={(e) => setDept(e.target.value)}>
          {departments.map((d) => (
            <option key={d.deptId} value={d.deptId}>{d.deptName}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="al-amount">{T.amount}</Label>
        <Input id="al-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} placeholder={T.allocateUpTo(yen(unallocated))} required />
      </div>
      <div className="flex items-end gap-2 md:col-span-2 md:justify-end">
        <Button type="submit" disabled={pending}>{T.allocate}</Button>
      </div>
      {error && <div className="md:col-span-4"><ErrorAlert>{error}</ErrorAlert></div>}
    </form>
  );
}

/** 融通。出す部署は割当のある部署から、受け取る部署は全部の部署から選ぶ */
export function TransferForm({
  fiscalYearId,
  source,
  fromDepartments,
  toDepartments,
  onDone,
}: {
  fiscalYearId: string;
  source: AccountingSource;
  fromDepartments: { deptId: string; deptName: string }[];
  toDepartments: { deptId: string; deptName: string }[];
  onDone: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [from, setFrom] = useState(fromDepartments[0]?.deptId ?? '');
  const [to, setTo] = useState(
    toDepartments.find((d) => d.deptId !== fromDepartments[0]?.deptId)?.deptId ?? '',
  );
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(() => accountingApi.transfer({ fiscalYearId, source, fromDeptId: from, toDeptId: to, amountYen: Number(amount), reason }), {
      success: T.transferDone,
      onSuccess: () => {
        onDone();
        void revalidate();
      },
    });
  };

  return (
    <form onSubmit={submit} className="mt-4 grid gap-3 rounded-lg border p-4 md:grid-cols-5" aria-label={T.transferLabel}>
      <div className="grid gap-1.5">
        <Label htmlFor="tr-from">{T.fromDept}</Label>
        <select id="tr-from" className="border-input h-9 rounded-md border bg-transparent px-2" value={from} onChange={(e) => setFrom(e.target.value)}>
          {fromDepartments.map((d) => (
            <option key={d.deptId} value={d.deptId}>{d.deptName}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="tr-to">{T.toDept}</Label>
        <select id="tr-to" className="border-input h-9 rounded-md border bg-transparent px-2" value={to} onChange={(e) => setTo(e.target.value)}>
          {toDepartments.map((d) => (
            <option key={d.deptId} value={d.deptId}>{d.deptName}</option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="tr-amount">{T.amount}</Label>
        <Input id="tr-amount" inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="tr-reason">{T.reason}</Label>
        <Input id="tr-reason" value={reason} onChange={(e) => setReason(e.target.value)} />
      </div>
      <div className="flex items-end gap-2">
        <Button type="submit" disabled={pending || !from || !to || from === to || !amount}>
          {T.submitTransfer}
        </Button>
        <Button type="button" variant="outline" onClick={onDone}>
          {T.cancel}
        </Button>
      </div>
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </form>
  );
}

function History({
  fiscalYearId,
  budget,
  canManage,
  label,
}: {
  fiscalYearId: string;
  budget: AccountingBudget;
  canManage: boolean;
  label: (id: string) => string;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  // 融通と、割当を減らした動き（取り消しは融通だけ）
  const transfers = budget.movements.filter((m) => m.kind === 'transfer' || m.kind === 'reduction');
  const names = new Map<string, string>();
  for (const s of budget.sources) for (const d of s.departments) names.set(d.deptId, d.deptName);
  const name = (id: string | null | undefined) => (id ? names.get(id) ?? '' : '');
  if (transfers.length === 0) return null;
  return (
    <Section title={T.history}>
      {error && <Notice kind="error">{error}</Notice>}
      <ul className="divide-y rounded-lg border">
        {transfers.map((m) => (
          <li key={m.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
            <span className="text-muted-foreground">{label(m.source)}</span>
            <span className="font-medium">
              {m.kind === 'reduction' ? T.reduceTo(name(m.fromDeptId)) : T.fromTo(name(m.fromDeptId), name(m.toDeptId))}
            </span>
            <span className="text-muted-foreground basis-full">{m.reason}</span>
            <span className="tabular-nums">{T.yenOf(yen(m.amountYen))}</span>
            {m.kind === 'transfer' && canManage && (
              <Button
                variant="outline"
                size="sm"
                disabled={pending}
                onClick={() => {
                  void run(() => accountingApi.reverse(fiscalYearId, m.id), { success: T.reverseDone, onSuccess: () => { void revalidate(); } });
                }}
              >
                {T.reverse}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Section>
  );
}

