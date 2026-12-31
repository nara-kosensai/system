import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link, useLoaderData, useLocation, useNavigate } from 'react-router';
import { Button, cn } from '@kosensai/ui';
import { Empty, Page, PageHeader } from '@/components/Page';
import { FilterBar } from '@/components/FilterBar';
import { md } from '@/lib/datetime';
import { useIsDesktop } from '@/lib/useIsDesktop';
import {
  kindLabel,
  statusLabel,
  type ParticipationKind,
  type ParticipationStatus,
} from '@/lib/orgs';
import {
  CELL_STATUSES,
  DUE_WITHIN_OPTIONS,
  cellViewOf,
  isOverdue,
  rowsFor,
  summaryOf,
  type SummaryKey,
  statusCsvHref,
  statusHref,
  visibleRange,
  type StatusData,
  type StatusQuery,
} from '@/lib/reviewStatus';
import type { MatrixCell, MatrixRequirement, MatrixRow } from '@/lib/reviews';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.reviewStatus;

/** 表の寸法（px）。行は高さを固定して、見える範囲だけ描く */
const NAME_W = 210;
const CELL_W = 124;
const HEAD_H = 88;
const ROW_H = 64;

const PARTICIPATION_STATUSES: ParticipationStatus[] = [
  'applied',
  'reviewing',
  'confirmed',
  'preparing',
  'ready',
  'suspended',
  'ended',
  'settled',
];
const KINDS: ParticipationKind[] = ['exhibit', 'shop', 'stage'];

const CHIP =
  'border-input bg-background h-11 w-full rounded-md border px-2 text-sm sm:h-9 sm:w-auto';
/** スマホは名前を上に置く（2列に並ぶので、横に置くと重なる） */
const FIELD = 'flex min-w-0 flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2';

/** 提出の状況（マトリクス）。年度・絞り込みは URL に持つ。CSV は同じ絞り込みで、管理者だけに出す（13-FR-29） */
export function ReviewStatus() {
  const data = useLoaderData<StatusData>();
  const { edition, query, matrix, years, departments, me } = data;
  const navigate = useNavigate();
  const [now] = useState(() => Date.now());

  const change = (c: Partial<StatusQuery>) => {
    void navigate(statusHref(query, c), { replace: true });
  };
  const isDesktop = useIsDesktop();
  const [text, setText] = useState('');
  const [sort, setSort] = useState<'stuck' | 'name'>('stuck');
  const shownRows = useMemo(() => {
    if (!matrix) return [];
    const q = text.trim();
    const base = rowsFor(matrix.rows, query).filter(
      (r) => q === '' || `${r.organizationName}${r.participationName}`.includes(q),
    );
    const stuck = (r: MatrixRow) => r.cells.filter((c) => c.late || c.status === 'returned').length;
    return sort === 'stuck'
      ? [...base].sort((a, b) => stuck(b) - stuck(a))
      : [...base].sort((a, b) => a.participationName.localeCompare(b.participationName, 'ja'));
  }, [matrix, query, text, sort]);

  return (
    <Page width="full">
      <PageHeader
        title={T.submissionStatusPageTitle}
        actions={
          <span className="hidden flex-wrap items-center gap-2 lg:flex">
            <select
              aria-label={T.editionFilterLabel}
              className={CHIP}
              value={edition ?? ''}
              onChange={(e) => change({ edition: e.target.value })}
            >
              {years.map((y) => (
                <option key={y.id} value={y.id}>
                  {y.name}
                  {y.isCurrent ? T.currentEditionOption : ''}
                </option>
              ))}
            </select>
            {edition && me?.isAdmin && (
              <Button variant="outline" size="sm" asChild>
                <a href={statusCsvHref(edition, query)} download>
                  {T.exportCsvButton}
                </a>
              </Button>
            )}
          </span>
        }
      />
      {/* スマホでは「絞り込み」を開くと出す。PC では最初から出す */}
      <details open={isDesktop || undefined} className="min-w-0">
        <summary className="text-primary mb-2 min-h-11 cursor-pointer list-none py-2 font-bold lg:hidden">
          {T.statusFilterButton}
        </summary>
        {/* スマホでは、年度と CSV もここに出す（PC は題の右に出す） */}
        <div className="mb-2 flex flex-wrap items-center gap-2 lg:hidden">
          <select
            aria-label={T.editionFilterLabel}
            className={CHIP}
            value={edition ?? ''}
            onChange={(e) => change({ edition: e.target.value })}
          >
            {years.map((y) => (
              <option key={y.id} value={y.id}>
                {y.name}
                {y.isCurrent ? T.currentEditionOption : ''}
              </option>
            ))}
          </select>
          {edition && me?.isAdmin && (
            <Button variant="outline" size="sm" asChild>
              <a href={statusCsvHref(edition, query)} download>
                {T.exportCsvButton}
              </a>
            </Button>
          )}
        </div>
        <FilterBar>
          <input
            type="search"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={T.searchPlaceholder}
            aria-label={T.searchPlaceholder}
            className={`${CHIP} min-w-0 flex-1 sm:max-w-xs`}
          />
          <label className="ml-auto flex items-center gap-2 text-sm">
            <span className="text-muted-foreground">{T.sortLabel}</span>
            <select
              className={CHIP}
              value={sort}
              onChange={(e) => setSort(e.target.value as 'stuck' | 'name')}
            >
              <option value="stuck">{T.sortStuck}</option>
              <option value="name">{T.sortName}</option>
            </select>
          </label>
          <label className={FIELD}>
            <span className="text-muted-foreground">{T.statusKindFilterLabel}</span>
            <select
              className={CHIP}
              value={query.kind ?? ''}
              onChange={(e) => change({ kind: (e.target.value || undefined) as ParticipationKind })}
            >
              <option value="">{T.statusAllOption}</option>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {kindLabel(k)}
                </option>
              ))}
            </select>
          </label>
          <details className="min-w-0 text-sm">
            <summary className="text-primary min-h-11 cursor-pointer list-none py-2 font-bold">
              {T.otherFiltersButton}
            </summary>
            <div className="flex flex-wrap items-center gap-3 pt-2">
              {departments.length > 0 && (
                <label className={FIELD}>
                  <span className="text-muted-foreground">{T.departmentFilterLabel}</span>
                  <select
                    className={CHIP}
                    value={query.ownerDepartmentId ?? ''}
                    onChange={(e) => change({ ownerDepartmentId: e.target.value || undefined })}
                  >
                    <option value="">{T.statusAllOption}</option>
                    {departments.map((d) => (
                      <option key={d.id} value={d.id}>
                        {d.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <label className={FIELD}>
                <span className="text-muted-foreground">{T.participationStateFilterLabel}</span>
                <select
                  className={CHIP}
                  value={query.participationStatus ?? ''}
                  onChange={(e) => change({ participationStatus: e.target.value || undefined })}
                >
                  <option value="">{T.statusAllOption}</option>
                  {PARTICIPATION_STATUSES.map((s) => (
                    <option key={s} value={s}>
                      {statusLabel(s)}
                    </option>
                  ))}
                </select>
              </label>
              <label className={FIELD}>
                <span className="text-muted-foreground">{T.cellFilterLabel}</span>
                <select
                  className={CHIP}
                  value={query.cellStatus ?? ''}
                  onChange={(e) =>
                    change({
                      cellStatus: (e.target.value || undefined) as StatusQuery['cellStatus'],
                    })
                  }
                >
                  <option value="">{T.statusAllOption}</option>
                  {CELL_STATUSES.map((s) => (
                    <option key={s} value={s}>
                      {cellViewOf({ status: s }).label}
                    </option>
                  ))}
                </select>
              </label>
              <label className={FIELD}>
                <span className="text-muted-foreground">{T.dueFilterLabel}</span>
                <select
                  className={CHIP}
                  value={query.dueWithinDays ?? ''}
                  onChange={(e) =>
                    change({
                      dueWithinDays: e.target.value === '' ? undefined : Number(e.target.value),
                    })
                  }
                >
                  <option value="">{T.anytimeOption}</option>
                  {DUE_WITHIN_OPTIONS.map((d) => (
                    <option key={d} value={d}>
                      {T.dueWithinDaysOption(d)}
                    </option>
                  ))}
                </select>
              </label>
              <label className="flex min-h-11 items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  className="size-4"
                  checked={query.mine}
                  onChange={(e) => change({ mine: e.target.checked })}
                />
                {T.reviewableOnlyFilter}
              </label>
            </div>
          </details>
        </FilterBar>
      </details>

      {!matrix ? (
        <Empty>{TEXTS.common.noEdition}</Empty>
      ) : matrix.requirements.length === 0 || rowsFor(matrix.rows, query).length === 0 ? (
        <Empty>{TEXTS.common.noMatch}</Empty>
      ) : (
        <>
          <SummaryStrip
            counts={summaryOf(rowsFor(matrix.rows, query))}
            query={query}
            change={change}
          />
          <div className="hidden lg:block">
            <MatrixGrid
              requirements={matrix.requirements}
              rows={shownRows}
              edition={edition!}
              isAdmin={me?.isAdmin === true}
              now={now}
            />
          </div>
          {/* スマホ：止まっている団体を、カードの一覧で出す（遅れ・直し待ちのあるもの） */}
          <div className="flex items-baseline justify-between lg:hidden">
            <h2 className="font-bold">{T.stuckGroupsHeading}</h2>
            <span className="text-muted-foreground text-sm tabular-nums">
              {T.stuckGroupsCount(
                shownRows.filter((r) => r.cells.some((c) => c.late || c.status === 'returned'))
                  .length,
              )}
            </span>
          </div>
          <ul className="space-y-3 lg:hidden">
            {shownRows
              .filter((r) => r.cells.some((c) => c.late || c.status === 'returned'))
              .map((r) => {
                const targeted = r.cells.filter((c) => c.status !== 'not_applicable');
                const approvedN = targeted.filter((c) => c.status === 'approved').length;
                const stuckCells = matrix.requirements.flatMap((req) => {
                  const cell = r.cells.find((c) => c.requirementId === req.id);
                  return cell && (cell.late || cell.status === 'returned') ? [{ req, cell }] : [];
                });
                return (
                  <li key={r.participationId} className="space-y-2 rounded-lg border p-4">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <p className="font-bold break-words">{r.participationName}</p>
                        <p className="text-muted-foreground text-sm break-words">
                          {r.organizationName}・{kindLabel(r.kind)}
                        </p>
                      </div>
                      {targeted.length > 0 && (
                        <span className="shrink-0 text-sm tabular-nums">
                          {T.approvalCountShort(approvedN, targeted.length)}
                        </span>
                      )}
                    </div>
                    <ul className="divide-y">
                      {stuckCells.map(({ req, cell }) => (
                        <li
                          key={req.id}
                          className="flex items-center justify-between gap-2 py-2 text-sm"
                        >
                          <span className="min-w-0 break-words">{req.name}</span>
                          <CellView cell={cell} />
                        </li>
                      ))}
                    </ul>
                  </li>
                );
              })}
          </ul>
        </>
      )}
    </Page>
  );
}

const TONE_CLASS: Record<string, string> = {
  neutral: 'text-muted-foreground',
  pending: 'text-foreground/80',
  progress: 'text-primary',
  success: 'text-success',
  danger: 'text-destructive',
};

/** 固定の見出し行と団体の列を持つ表。行は見える範囲だけ描く */
function MatrixGrid({
  requirements,
  rows,
  edition,
  isAdmin,
  now,
}: {
  requirements: MatrixRequirement[];
  rows: MatrixRow[];
  edition: string;
  isAdmin: boolean;
  now: number;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [view, setView] = useState({ top: 0, height: 480 });
  const [cellW, setCellW] = useState(CELL_W);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => {
      setView((v) => ({ ...v, height: el.clientHeight || v.height }));
      const fit = Math.floor((el.clientWidth - NAME_W) / Math.max(1, requirements.length));
      setCellW(Math.max(CELL_W, fit));
    };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [requirements.length]);

  const range = visibleRange(view.top, view.height - HEAD_H, ROW_H, rows.length);
  const width = NAME_W + requirements.length * cellW;

  return (
    <div
      ref={box}
      role="region"
      aria-label={T.matrixGridAriaLabel}
      tabIndex={0}
      onScroll={(e) => {
        const top = e.currentTarget.scrollTop;
        setView((v) => (v.top === top ? v : { ...v, top }));
      }}
      className="bg-card relative max-h-[70vh] overflow-auto rounded-lg border"
    >
      <div className="relative" style={{ width }}>
        <div className="bg-card sticky top-0 z-20 flex border-b" style={{ height: HEAD_H }}>
          <div
            className="bg-card sticky left-0 z-30 flex shrink-0 items-end border-r px-2 pb-1.5 text-xs font-medium"
            style={{ width: NAME_W }}
          >
            {T.matrixOrgHeader}
          </div>
          {requirements.map((r) => (
            <div
              key={r.id}
              className={cn(
                'flex shrink-0 flex-col justify-end gap-0.5 border-r px-2 pb-1 text-xs',
                r.dueAt && isOverdue(r.dueAt, now) && 'bg-destructive/5',
              )}
              style={{ width: cellW }}
            >
              <Link
                to={`/review/requirements/${r.id}?edition=${edition}`}
                className="text-primary line-clamp-2 leading-tight font-medium hover:underline"
              >
                {r.name}
              </Link>
              <span className="text-muted-foreground tabular-nums">
                {r.dueAt ? T.matrixDueDate(md(r.dueAt)) : T.noDueDate}
              </span>
              <span className="text-muted-foreground tabular-nums">
                {T.matrixApprovedCount(r.approved, r.targets)}
              </span>
              <span
                aria-hidden
                className="bg-muted mt-0.5 block h-1 w-full overflow-hidden rounded-full"
              >
                <span
                  className="bg-success block h-full"
                  style={{
                    width: `${r.targets > 0 ? Math.min(100, (r.approved / r.targets) * 100) : 0}%`,
                  }}
                />
              </span>
            </div>
          ))}
        </div>
        <div className="relative" style={{ height: rows.length * ROW_H }}>
          {rows.slice(range.start, range.end).map((row, i) => (
            <MatrixRowView
              key={row.participationId}
              row={row}
              requirements={requirements}
              top={(range.start + i) * ROW_H}
              width={width}
              cellW={cellW}
              isAdmin={isAdmin}
              now={now}
            />
          ))}
        </div>
      </div>
    </div>
  );
}

function MatrixRowView({
  row,
  requirements,
  top,
  width,
  cellW,
  isAdmin,
  now,
}: {
  row: MatrixRow;
  requirements: MatrixRequirement[];
  top: number;
  width: number;
  cellW: number;
  isAdmin: boolean;
  now: number;
}) {
  const byReq = new Map<string, MatrixCell>(row.cells.map((c) => [c.requirementId, c]));
  const targeted = row.cells.filter((c) => c.status !== 'not_applicable');
  const approvedN = targeted.filter((c) => c.status === 'approved').length;
  return (
    <div className="absolute left-0 flex border-b" style={{ top, height: ROW_H, width }}>
      <div
        className="bg-card sticky left-0 z-10 flex shrink-0 items-center gap-2 border-r px-2"
        style={{ width: NAME_W }}
      >
        <div className="flex min-w-0 flex-1 flex-col">
          {isAdmin ? (
            <Link
              to={`/orgs/${row.participationId}`}
              className="text-primary truncate text-sm font-medium hover:underline"
            >
              {row.participationName}
            </Link>
          ) : (
            <span className="truncate text-sm font-medium">{row.participationName}</span>
          )}
          <span className="text-muted-foreground truncate text-xs">
            {row.organizationName}・{kindLabel(row.kind)}
          </span>
        </div>
        {targeted.length > 0 && (
          <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
            {approvedN}/{targeted.length}
          </span>
        )}
      </div>
      {requirements.map((r) => {
        const cell = byReq.get(r.id);
        const dueAt = cell?.extendedDueAt ?? r.dueAt;
        return (
          <div
            key={r.id}
            className={cn(
              'flex shrink-0 items-center border-r',
              dueAt && isOverdue(dueAt, now) && 'bg-destructive/5',
            )}
            style={{ width: cellW }}
          >
            {cell ? (
              <CellView cell={cell} />
            ) : (
              <span className="text-muted-foreground px-2 text-sm">—</span>
            )}
          </div>
        );
      })}
    </div>
  );
}

function CellView({ cell }: { cell: MatrixCell }) {
  const { pathname, search } = useLocation();
  const base = cellViewOf(cell);
  const v = cell.late ? { ...base, label: T.summaryLate, tone: 'danger' } : base;
  const fill = cell.late
    ? 'bg-destructive/10'
    : cell.status === 'returned'
      ? 'bg-amber-100'
      : cell.status === 'submitted' || cell.status === 'reviewing'
        ? 'bg-sky-100'
        : cell.status === 'approved'
          ? 'bg-success/10'
          : '';
  const body: ReactNode = (
    <span
      className={cn(
        'flex min-h-11 w-full flex-col justify-center gap-0.5 px-2 text-left text-xs leading-tight',
        TONE_CLASS[v.tone],
        fill,
      )}
    >
      <span className="flex flex-wrap items-center gap-x-1 gap-y-0.5">
        <span aria-hidden className="shrink-0 text-sm">
          {v.symbol}
        </span>
        <span className="font-medium whitespace-nowrap">{v.label}</span>
      </span>
      {cell.extendedDueAt && (
        <span className="text-muted-foreground tabular-nums">
          {TEXTS.dueExtension.badge(md(cell.extendedDueAt))}
        </span>
      )}
    </span>
  );
  if (cell.status === 'not_applicable')
    return <span className="px-2 text-sm text-muted-foreground">{T.cellViewNotApplicable}</span>;
  if (cell.submissionId && cell.readable)
    return (
      <Link
        to={`/review/submissions/${cell.submissionId}`}
        state={{ back: { to: pathname + search, label: T.submissionStatusPageTitle } }}
        className="hover:bg-accent/60 block h-full w-full"
        aria-label={T.openReviewCellLabel(v.label)}
      >
        {body}
      </Link>
    );
  return body;
}

/** 状況の上の数（遅れ・審査待ち・直し待ち・承認済み）。押すと、その状態の行だけに絞る（もう一度押すと外す） */
function SummaryStrip({
  counts,
  query,
  change,
}: {
  counts: { late: number; waiting: number; fixing: number; approved: number };
  query: StatusQuery;
  change: (c: Partial<StatusQuery>) => void;
}) {
  const items: [SummaryKey, string, number, string][] = [
    ['late', T.summaryLate, counts.late, T.summaryLateHint],
    ['waiting', T.summaryWaiting, counts.waiting, T.summaryWaitingHint],
    ['fixing', T.summaryFixing, counts.fixing, T.summaryFixingHint],
    ['approved', T.summaryApproved, counts.approved, T.summaryApprovedHint],
  ];
  return (
    <div
      role="group"
      aria-label={T.summaryAria}
      className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-4"
    >
      {items.map(([key, label, n, hint]) => {
        const on = query.summary === key;
        const late = key === 'late' && n > 0;
        return (
          <button
            key={key}
            type="button"
            aria-pressed={on}
            onClick={() => change({ summary: on ? undefined : key })}
            className={cn(
              'flex flex-col items-start gap-1 rounded-lg border p-2 text-left transition-colors sm:p-3',
              on ? 'border-primary bg-primary/5 ring-primary ring-1' : 'hover:bg-muted/60',
              late && 'border-destructive/50 bg-destructive/5',
            )}
          >
            <span
              className={cn(
                'text-sm',
                late ? 'text-destructive font-bold' : 'text-muted-foreground',
              )}
            >
              {label}
            </span>
            <span
              className={cn(
                'text-xl font-bold tabular-nums sm:text-2xl',
                late && 'text-destructive',
              )}
            >
              {n}
            </span>
            <span className="text-muted-foreground hidden text-xs sm:inline">{hint}</span>
          </button>
        );
      })}
    </div>
  );
}
