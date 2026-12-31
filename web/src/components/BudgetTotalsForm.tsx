import { ErrorAlert, Notice } from '@/components/Page';
import { accountingApi, isCustomSource, yen, type AccountingSourceBudget } from '@/lib/accounting';
import { ProblemError } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';
import { Button, Input, Label } from '@kosensai/ui';
import { useState, type FormEvent } from 'react';
import { useRevalidator } from 'react-router';

const T = TEXTS.accounting;

/** 金額の入力を数にする。全角数字は半角に直し、空は 0。数字以外が混じれば null（保存できない） */
export function parseYen(raw: string): number | null {
  const half = raw.trim().replace(/[０-９]/g, (d) => String.fromCharCode(d.charCodeAt(0) - 0xfee0));
  if (half === '') return 0;
  if (!/^\d+$/.test(half)) return null;
  return Number(half);
}

/** 保存のエラー（サーバーの問題の種類から、分かる日本語にする） */
export function sourceErrorMessage(e: unknown): string {
  if (e instanceof ProblemError) {
    switch (e.problem) {
      case 'budget-source-in-use':
        return T.errSourceInUse;
      case 'budget-source-name-invalid':
        return T.errSourceName;
      case 'budget-insufficient':
        return T.errInsufficient;
      case 'invalid-budget':
        return T.errInvalidBudget;
      case 'accounting-not-allowed':
        return T.errSourceForbidden;
    }
  }
  return T.errSaveFailed;
}

const NAME_MAX = 50;

/** 任意の財源の行。保存ずみは source がある（消すと、サーバーの財源を消す） */
type Row = { key: string; source?: string; name: string; total: string };

/**
 * 財源の総額の設定（会計の担当・管理者）。学生会（総額と予備費、委員会費は差し引き）・後援会・そのほかの予算（名前つき）を、1回の保存で決める。
 * 金額は数字だけ（全角は半角に直す）。割当済みの額を下回る総額は、保存の前に知らせる（決めるのはサーバー）。
 */
export function BudgetTotalsForm({
  fiscalYearId,
  sources,
  onDone,
}: {
  fiscalYearId: string;
  sources: AccountingSourceBudget[];
  onDone: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const byId = (id: string) => sources.find((s) => s.source === id);
  // 割当済みの額（総額 − 未割当）。部長には総額が返らないが、このフォームは会計の担当だけ使う
  const allocated = (id: string) => {
    const s = byId(id);
    return Math.max(0, (s?.totalYen ?? 0) - (s?.unallocatedYen ?? 0));
  };

  const [student, setStudent] = useState(
    String((byId('committee_fee')?.totalYen ?? 0) + (byId('reserve')?.totalYen ?? 0)),
  );
  const [reserve, setReserve] = useState(String(byId('reserve')?.totalYen ?? 0));
  const [sponsor, setSponsor] = useState(String(byId('sponsor_aid')?.totalYen ?? 0));
  const [rows, setRows] = useState<Row[]>(() =>
    sources
      .filter((s) => isCustomSource(s.source))
      .map((s) => ({
        key: s.source,
        source: s.source,
        name: s.name,
        total: String(s.totalYen ?? 0),
      })),
  );
  const [removed, setRemoved] = useState<string[]>([]);
  const [seq, setSeq] = useState(0);

  const studentNum = parseYen(student);
  const reserveNum = parseYen(reserve);
  const sponsorNum = parseYen(sponsor);
  const committeeNum = studentNum !== null && reserveNum !== null ? studentNum - reserveNum : null;
  const committeeAlloc = allocated('committee_fee');
  const reserveAlloc = allocated('reserve');
  const sponsorAlloc = allocated('sponsor_aid');

  // 保存を止める理由（先頭の一つ）。割当済みを下回るだけなら止めず、下に知らせる
  // 既定の3つの名前（サーバーの表示名）。任意の財源は、これと同じ名前にできない
  const defaultNames = sources.filter((s) => !isCustomSource(s.source)).map((s) => s.name);
  const blocking = (() => {
    if (studentNum === null || reserveNum === null || sponsorNum === null)
      return T.totalsInvalidAmount;
    if (committeeNum !== null && committeeNum < 0) return T.totalsNegative;
    const seen = new Set<string>();
    for (const r of rows) {
      if (parseYen(r.total) === null) return T.totalsInvalidAmount;
      const name = r.name.trim();
      if (name === '') return T.totalsNameRequired;
      if ([...name].length > NAME_MAX) return T.totalsNameTooLong;
      if (defaultNames.includes(name)) return T.totalsNameReserved;
      if (seen.has(name)) return T.totalsNameDuplicate;
      seen.add(name);
    }
    return null;
  })();

  const warnings: string[] = [];
  if (committeeNum !== null && committeeNum < committeeAlloc) {
    warnings.push(T.totalsUnder(byId('committee_fee')?.name ?? '', yen(committeeAlloc)));
  }
  if (reserveNum !== null && reserveNum < reserveAlloc) {
    warnings.push(T.totalsUnder(byId('reserve')?.name ?? '', yen(reserveAlloc)));
  }
  if (sponsorNum !== null && sponsorNum < sponsorAlloc) {
    warnings.push(T.totalsUnder(byId('sponsor_aid')?.name ?? '', yen(sponsorAlloc)));
  }
  for (const r of rows) {
    const n = parseYen(r.total);
    if (r.source && n !== null && n < allocated(r.source)) {
      warnings.push(T.totalsUnder(r.name.trim(), yen(allocated(r.source))));
    }
  }

  const setRow = (key: string, patch: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...patch } : r)));
  const removeRow = (r: Row) => {
    if (r.source) setRemoved((ids) => [...ids, r.source as string]);
    setRows((rs) => rs.filter((x) => x.key !== r.key));
  };
  const addRow = () => {
    const n = seq + 1;
    setSeq(n);
    setRows((rs) => [...rs, { key: `new-${n}`, name: '', total: '' }]);
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (
      blocking ||
      studentNum === null ||
      reserveNum === null ||
      sponsorNum === null ||
      committeeNum === null
    )
      return;
    const items = [
      { source: 'committee_fee', totalYen: committeeNum },
      { source: 'reserve', totalYen: reserveNum },
      { source: 'sponsor_aid', totalYen: sponsorNum },
      ...rows.map((r) => ({
        ...(r.source ? { source: r.source } : {}),
        name: r.name.trim(),
        totalYen: parseYen(r.total) ?? 0,
      })),
    ];
    void run(
      () =>
        accountingApi.putSources(fiscalYearId, { items, remove: removed }).catch((err: unknown) => {
          throw new Error(sourceErrorMessage(err));
        }),
      {
        success: T.totalsSaved,
        onSuccess: () => {
          onDone();
          void revalidate();
        },
      },
    );
  };

  return (
    <form
      onSubmit={submit}
      className="mt-4 grid min-w-0 gap-5 rounded-lg border p-4"
      aria-label={T.totalsTitle}
    >
      <p className="text-muted-foreground text-sm">{T.totalsIntro}</p>

      <section className="grid min-w-0 gap-3">
        <h3 className="font-medium">{T.totalsStudent}</h3>
        <div className="grid min-w-0 gap-3 sm:grid-cols-2">
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="bt-student">{T.totalsStudent}</Label>
            <Input
              id="bt-student"
              inputMode="numeric"
              value={student}
              onChange={(e) => setStudent(e.target.value)}
            />
            <span className="text-muted-foreground text-xs tabular-nums">
              {T.totalsAllocated(yen(committeeAlloc + reserveAlloc))}
            </span>
          </div>
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="bt-reserve">{T.totalsReserve}</Label>
            <Input
              id="bt-reserve"
              inputMode="numeric"
              value={reserve}
              onChange={(e) => setReserve(e.target.value)}
            />
            <span className="text-muted-foreground text-xs tabular-nums">
              {T.totalsAllocated(yen(reserveAlloc))}
            </span>
          </div>
        </div>
        <p className="text-sm">
          {T.totalsCommittee}{' '}
          <span
            className={`font-semibold tabular-nums ${committeeNum !== null && committeeNum < 0 ? 'text-destructive' : ''}`}
          >
            {committeeNum === null ? '—' : yen(committeeNum)}
          </span>{' '}
          {T.yenUnit}
          <span className="text-muted-foreground ml-2 text-xs tabular-nums">
            {T.totalsAllocated(yen(committeeAlloc))}
          </span>
        </p>
      </section>

      <section className="grid min-w-0 gap-3">
        <h3 className="font-medium">{T.totalsSponsor}</h3>
        <div className="grid min-w-0 gap-1.5 sm:max-w-sm">
          <Label htmlFor="bt-sponsor">{T.totalsSponsor}</Label>
          <Input
            id="bt-sponsor"
            inputMode="numeric"
            value={sponsor}
            onChange={(e) => setSponsor(e.target.value)}
          />
          <span className="text-muted-foreground text-xs tabular-nums">
            {T.totalsAllocated(yen(sponsorAlloc))}
          </span>
        </div>
      </section>

      <section className="grid min-w-0 gap-3">
        <h3 className="font-medium">{T.totalsOther}</h3>
        <p className="text-muted-foreground text-xs">{T.totalsOtherNote}</p>
        {rows.map((r) => (
          <div
            key={r.key}
            className="grid min-w-0 gap-3 rounded-md border p-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
          >
            <div className="grid min-w-0 gap-1.5">
              <Label htmlFor={`bt-name-${r.key}`}>{T.totalsName}</Label>
              <Input
                id={`bt-name-${r.key}`}
                value={r.name}
                placeholder={T.totalsNamePlaceholder}
                onChange={(e) => setRow(r.key, { name: e.target.value })}
              />
            </div>
            <div className="grid min-w-0 gap-1.5">
              <Label htmlFor={`bt-total-${r.key}`}>{T.totalsAmount}</Label>
              <Input
                id={`bt-total-${r.key}`}
                inputMode="numeric"
                placeholder="0"
                value={r.total}
                onChange={(e) => setRow(r.key, { total: e.target.value })}
              />
              {r.source && (
                <span className="text-muted-foreground text-xs tabular-nums">
                  {T.totalsAllocated(yen(allocated(r.source)))}
                </span>
              )}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => removeRow(r)}>
              {r.source ? T.totalsRemoveSaved : T.totalsRemoveNew}
            </Button>
          </div>
        ))}
        <Button type="button" variant="outline" className="justify-self-start" onClick={addRow}>
          {T.totalsAddRow}
        </Button>
      </section>

      {warnings.map((w) => (
        <Notice key={w} kind="warning">
          {w}
        </Notice>
      ))}
      {blocking && <ErrorAlert>{blocking}</ErrorAlert>}
      {error && <ErrorAlert>{error}</ErrorAlert>}

      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={pending || blocking !== null}>
          {T.totalsSave}
        </Button>
        <Button type="button" variant="outline" onClick={onDone}>
          {T.totalsClose}
        </Button>
      </div>
    </form>
  );
}
