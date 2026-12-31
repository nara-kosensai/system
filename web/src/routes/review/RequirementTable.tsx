import { useState } from 'react';
import { Link, useLoaderData, useLocation, useParams, useRevalidator } from 'react-router';
import { Alert, AlertDescription, AlertTitle, Button, StatusBadge, cn } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Empty, Page, PageHeader, Stat } from '@/components/Page';
import { md, mdhm } from '@/lib/datetime';
import { candidatesOf } from '@/lib/dueExtensions';
import { ProblemError } from '@/lib/auth';
import { submissionStatusLabel } from '@/lib/orgs';
import {
  cellTextOf,
  selectableIds,
  sumOf,
  summarizeBulk,
  titleOfColumn,
  type RequirementTableData,
} from '@/lib/reviewRequirement';
import { statusHref } from '@/lib/reviewStatus';
import {
  bulkApproveSubmissions,
  fetchReviewSummary,
  type BulkApproveResult,
  type RequirementSubmissionRow,
} from '@/lib/reviews';
import { TEXTS } from '@/lib/texts';
import { useSetQueryParams } from '@/lib/useQueryParam';
import { DueExtensionSection } from './DueExtensions';

const T = TEXTS.reviewRequirementTable;

const TONE: Record<
  string,
  'neutral' | 'progress' | 'pending' | 'attention' | 'success' | 'danger'
> = {
  not_started: 'pending',
  draft: 'pending',
  submitted: 'progress',
  reviewing: 'progress',
  approved: 'success',
  returned: 'danger',
  rejected: 'danger',
};

/** 要件ごとの提出の表。列は ?cols= で選び、審査できる行だけ一括で承認できる */
export function ReviewRequirement() {
  const data = useLoaderData<RequirementTableData>();
  const { requirement, rows, form, keys, cols, edition, due } = data;
  const { requirementId = '' } = useParams();
  const confirm = useConfirm();
  const revalidator = useRevalidator();
  const setParams = useSetQueryParams();
  const [picked, setPicked] = useState<Set<string>>(() => new Set());
  const [result, setResult] = useState<ReturnType<typeof summarizeBulk> | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const selectable = new Set(selectableIds(rows));
  const chosen = [...picked].filter((id) => selectable.has(id));
  const title = requirement?.name ?? T.requirementTableTitle;
  const backTo = edition ? statusHref({ edition, mine: false }) : '/review/status';

  const setCols = (next: string[]) =>
    setParams({ cols: next.length === keys.length ? null : next.join(',') });

  const approve = async () => {
    if (chosen.length === 0) return;
    const ok = await confirm({
      title: T.approveConfirmTitle(chosen.length),
      description: T.approveConfirmDescription,
      confirmLabel: TEXTS.common.approve,
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      const r: BulkApproveResult = await bulkApproveSubmissions(chosen);
      setResult(summarizeBulk(r, rows));
      setPicked(new Set());
      void revalidator.revalidate();
      void fetchReviewSummary().catch(() => undefined);
    } catch (e) {
      setError(e instanceof ProblemError ? e.message : T.approveFailed);
    } finally {
      setBusy(false);
    }
  };

  const toggle = (id: string) =>
    setPicked((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const approved = rows.filter((r) => r.status === 'approved').length;

  return (
    <Page width="full">
      <PageHeader
        title={title}
        back={{ to: backTo, label: T.submissionStatusTitle }}
        badges={
          requirement ? (
            <span className="text-muted-foreground text-sm">
              {requirement.required ? TEXTS.common.required : T.optionalBadge}
              {requirement.dueAt ? T.dueDateBadge(mdhm(requirement.dueAt)) : ''}
            </span>
          ) : undefined
        }
      />

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label={T.submissionCountLabel} value={rows.length} />
        <Stat label={T.approvedLabel} value={approved} />
        <Stat label={T.reviewableLabel} value={selectable.size} />
        <Stat label={T.selectedLabel} value={chosen.length} />
      </div>

      {due && (
        <DueExtensionSection
          requirementId={requirementId}
          data={due}
          candidates={candidatesOf(rows)}
        />
      )}

      {/* 一括承認のバー（表の上に固定。下部タブやメニューと重ならない） */}
      <div className="bg-background/95 sticky top-0 z-30 flex new-design:lg:top-11 flex-wrap items-center gap-2 border-b py-2 backdrop-blur">
        <span className="text-sm tabular-nums">{T.selectedCount(chosen.length)}</span>
        <Button size="sm" disabled={chosen.length === 0 || busy} onClick={() => void approve()}>
          {T.approveSelectedButton}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={chosen.length === 0}
          onClick={() => setPicked(new Set())}
        >
          {T.clearSelectionButton}
        </Button>
        {selectable.size > 0 && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setPicked(new Set(selectable))}
            disabled={chosen.length === selectable.size}
          >
            {T.selectAllReviewableButton}
          </Button>
        )}
      </div>

      {error && <ErrorAlert>{error}</ErrorAlert>}
      {result && (
        <Alert variant={result.failed > 0 ? 'destructive' : 'default'}>
          <AlertTitle>{T.approveResultSummary(result.approved, result.failed)}</AlertTitle>
          {result.failures.length > 0 && (
            <AlertDescription>
              <ul className="mt-1 list-disc space-y-0.5 pl-5">
                {result.failures.map((f) => (
                  <li key={f.submissionId}>
                    {f.name}: {f.reason}
                  </li>
                ))}
              </ul>
            </AlertDescription>
          )}
        </Alert>
      )}

      {keys.length > 0 && (
        <fieldset className="space-y-1">
          <legend className="text-muted-foreground text-sm">{T.visibleColumnsLegend}</legend>
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {keys.map((k) => (
              <label key={k} className="flex min-h-9 items-center gap-1.5 text-sm">
                <input
                  type="checkbox"
                  className="size-4"
                  checked={cols.includes(k)}
                  onChange={() =>
                    setCols(
                      cols.includes(k)
                        ? cols.filter((c) => c !== k)
                        : keys.filter((c) => c === k || cols.includes(c)),
                    )
                  }
                />
                {titleOfColumn(form, k)}
              </label>
            ))}
          </div>
        </fieldset>
      )}

      {rows.length === 0 ? (
        <Empty>{T.noSubmissions}</Empty>
      ) : (
        <>
          <DesktopTable
            rows={rows}
            cols={cols}
            form={form}
            picked={picked}
            selectable={selectable}
            onToggle={toggle}
          />
          <MobileCards
            rows={rows}
            cols={cols}
            form={form}
            picked={picked}
            selectable={selectable}
            onToggle={toggle}
          />
        </>
      )}
    </Page>
  );
}

type TableProps = {
  rows: RequirementSubmissionRow[];
  cols: string[];
  form: RequirementTableData['form'];
  picked: Set<string>;
  selectable: Set<string>;
  onToggle: (id: string) => void;
};

function DesktopTable({ rows, cols, form, picked, selectable, onToggle }: TableProps) {
  return (
    <div className="bg-card hidden max-h-[65vh] overflow-auto rounded-lg border md:block">
      <table className="w-full border-separate border-spacing-0 text-sm">
        <thead className="bg-card sticky top-0 z-20">
          <tr>
            <th className="bg-card sticky left-0 z-30 border-b px-2 py-2 text-left font-medium">
              <span className="sr-only">{T.selectColumnHeader}</span>
            </th>
            <th className="bg-card sticky left-10 z-30 min-w-40 border-b px-2 py-2 text-left font-medium">
              {T.orgAndParticipationHeader}
            </th>
            <th className="border-b px-2 py-2 text-left font-medium whitespace-nowrap">
              {TEXTS.common.status}
            </th>
            <th className="border-b px-2 py-2 text-left font-medium whitespace-nowrap">
              {T.revisionHeader}
            </th>
            {cols.map((k) => (
              <th key={k} className="min-w-32 border-b px-2 py-2 text-left font-medium">
                {titleOfColumn(form, k)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.submissionId} className="hover:bg-accent/40">
              <td className="bg-card sticky left-0 z-10 border-b px-2 align-top">
                <input
                  type="checkbox"
                  className="mt-3 size-5"
                  aria-label={T.selectRowLabel(r.organizationName, r.participationName)}
                  disabled={!selectable.has(r.submissionId)}
                  checked={picked.has(r.submissionId)}
                  onChange={() => onToggle(r.submissionId)}
                />
              </td>
              <td className="bg-card sticky left-10 z-10 border-b px-2 py-2 align-top">
                <SubmissionName row={r} />
              </td>
              <td className="border-b px-2 py-2 align-top whitespace-nowrap">
                <StatusCell row={r} />
              </td>
              <td className="border-b px-2 py-2 align-top tabular-nums whitespace-nowrap">
                {r.revisionNumber === null ? '—' : T.revisionNumberLabel(r.revisionNumber)}
              </td>
              {cols.map((k) => (
                <td key={k} className="max-w-64 border-b px-2 py-2 align-top break-words">
                  {cellTextOf(r.data?.[k])}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="font-medium">
            <td className="bg-card sticky left-0 border-t px-2 py-2" />
            <td className="bg-card sticky left-10 border-t px-2 py-2">{T.totalRowLabel}</td>
            <td className="border-t" />
            <td className="border-t" />
            {cols.map((k) => {
              const total = sumOf(rows, k);
              return (
                <td key={k} className="border-t px-2 py-2 tabular-nums">
                  {total === null ? '' : total.toLocaleString('ja-JP')}
                </td>
              );
            })}
          </tr>
        </tfoot>
      </table>
    </div>
  );
}

/** スマホは行をカードに（選べる行は先頭にチェック） */
function MobileCards({ rows, cols, form, picked, selectable, onToggle }: TableProps) {
  return (
    <ul className="space-y-2 md:hidden">
      {rows.map((r) => (
        <li
          key={r.submissionId}
          className={cn(
            'bg-card rounded-lg border p-3',
            picked.has(r.submissionId) && 'ring-primary ring-2',
          )}
        >
          <div className="flex items-start gap-3">
            <input
              type="checkbox"
              className="mt-1 size-5 shrink-0"
              aria-label={T.selectRowLabel(r.organizationName, r.participationName)}
              disabled={!selectable.has(r.submissionId)}
              checked={picked.has(r.submissionId)}
              onChange={() => onToggle(r.submissionId)}
            />
            <div className="min-w-0 flex-1 space-y-1.5">
              <SubmissionName row={r} />
              <StatusCell row={r} />
              <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-sm">
                <dt className="text-muted-foreground">{T.revisionHeader}</dt>
                <dd>{r.revisionNumber === null ? '—' : T.revisionNumberLabel(r.revisionNumber)}</dd>
                {cols.map((k) => (
                  <div key={k} className="contents">
                    <dt className="text-muted-foreground break-words">{titleOfColumn(form, k)}</dt>
                    <dd className="break-words">{cellTextOf(r.data?.[k])}</dd>
                  </div>
                ))}
              </dl>
            </div>
          </div>
        </li>
      ))}
    </ul>
  );
}

function SubmissionName({ row }: { row: RequirementSubmissionRow }) {
  const { pathname, search } = useLocation();
  return row.readable ? (
    <Link
      to={`/review/submissions/${row.submissionId}`}
      state={{ back: { to: pathname + search, label: T.perFormTableLink } }}
      className="text-primary block min-w-0 font-medium break-words hover:underline"
    >
      {row.participationName}
      <span className="text-muted-foreground block text-xs font-normal">
        {row.organizationName}
      </span>
    </Link>
  ) : (
    <span className="block min-w-0 font-medium break-words">
      {row.participationName}
      <span className="text-muted-foreground block text-xs font-normal">
        {row.organizationName}
      </span>
    </span>
  );
}

function StatusCell({ row }: { row: RequirementSubmissionRow }) {
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      <StatusBadge tone={TONE[row.status] ?? 'neutral'}>
        {submissionStatusLabel(row.status)}
      </StatusBadge>
      {row.late && <StatusBadge tone="attention">{T.lateBadge}</StatusBadge>}
      {row.extendedDueAt && (
        <span className="text-muted-foreground text-xs tabular-nums">
          {TEXTS.dueExtension.badge(md(row.extendedDueAt))}
        </span>
      )}
    </span>
  );
}
