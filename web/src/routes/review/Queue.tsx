import { useEffect, useMemo, useState } from 'react';
import { Link, useLoaderData, useLocation, useRevalidator, useSearchParams } from 'react-router';
import { Button, StatusBadge, cn } from '@kosensai/ui';
import { Printer, RefreshCw } from 'lucide-react';
import { Empty, Page, PageHeader } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { filterQueue } from '@/lib/reviewScreen';
import { fetchMyReviewCounts, type ReviewCounts } from '@/lib/reviews';
import { type ReviewItem } from '@/lib/reviews';
import { useQueryParam } from '@/lib/useQueryParam';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.reviewQueue;

const STATE_TABS: { value: 'waiting' | 'fixing' | 'done'; label: string }[] = [
  { value: 'waiting', label: T.tabWaiting },
  { value: 'fixing', label: T.tabFixing },
  { value: 'done', label: T.tabDone },
];

const SELECT =
  'h-11 w-full min-w-0 rounded-md border bg-background px-3 text-base sm:h-9 sm:w-auto sm:text-sm';

/**
 * 審査待ちの一覧（自分が今の段の担当のもの）。絞り込み（フォーム）は URL に持つ。
 * 行は審査の画面へ。URL の絞り込みをそのまま引き継ぐ（前後の提出へ移るときに同じ並びを使うため）。
 */
export function ReviewQueue() {
  const items = useLoaderData<ReviewItem[]>();
  const revalidator = useRevalidator();
  const search = useLocation().search;
  const [requirement, setRequirement] = useQueryParam('requirement');
  const [, setSearchParams] = useSearchParams();
  const rawState = new URLSearchParams(search).get('state');
  const state = rawState === 'fixing' || rawState === 'done' ? rawState : 'waiting';

  const requirements = useMemo(() => {
    const m = new Map<string, string>();
    for (const i of items) m.set(i.requirementId, i.requirementName);
    return [...m].map(([id, name]) => ({ id, name }));
  }, [items]);

  const [query, setQuery] = useState('');
  const [counts, setCounts] = useState<ReviewCounts | null>(null);
  useEffect(() => {
    let live = true;
    fetchMyReviewCounts()
      .then((c) => live && setCounts(c))
      .catch(() => live && setCounts(null));
    return () => {
      live = false;
    };
  }, [items]);
  const byQuery = filterQueue(items, { requirement }).filter((i) => {
    const q = query.trim();
    if (q === '') return true;
    return [i.organizationName, i.participationName, i.requirementName].some((t) => t.includes(q));
  });
  const shown = byQuery;
  const filtered = requirement !== null || query.trim() !== '';

  return (
    <Page width="wide">
      {/* 更新は題と同じ行の右端の小さなアイコン（件数の一行は出さない。タブの件数で分かる） */}
      <PageHeader
        title={
          <span className="flex w-full items-center justify-between gap-2">
            {TEXTS.review.queue}
            <Button
              variant="ghost"
              size="icon"
              className="size-11 sm:size-9"
              aria-label={TEXTS.common.update}
              title={TEXTS.common.update}
              onClick={() => void revalidator.revalidate()}
              disabled={revalidator.state === 'loading'}
            >
              <RefreshCw
                className={revalidator.state === 'loading' ? 'animate-spin' : undefined}
                aria-hidden
              />
            </Button>
          </span>
        }
        actions={
          <Link
            to="/review/exports"
            className="hover:bg-accent inline-flex h-11 items-center gap-1 rounded-md px-3 text-sm sm:h-9"
          >
            <Printer className="size-4" aria-hidden />
            {TEXTS.review.exportsLink}
          </Link>
        }
      />

      <div className="border-b flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
        <nav aria-label={T.stateTabsAria} className="flex gap-1">
          {STATE_TABS.map((t) => (
            <button
              key={t.value}
              type="button"
              className={`h-11 border-b-2 px-3 font-bold ${state === t.value ? 'border-primary text-primary' : 'text-muted-foreground border-transparent'}`}
              aria-current={state === t.value ? 'page' : undefined}
              onClick={() =>
                setSearchParams((prev) => {
                  const next = new URLSearchParams(prev);
                  if (t.value === 'waiting') next.delete('state');
                  else next.set('state', t.value);
                  return next;
                })
              }
            >
              {t.label}
              {counts && <span className="ml-1 tabular-nums">{counts[t.value]}</span>}
            </button>
          ))}
        </nav>
        <div className="mb-1 flex flex-wrap items-center gap-2">
          <input
            type="search"
            aria-label={T.searchAria}
            placeholder={T.searchPlaceholder}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className={cn(SELECT, 'min-w-0 flex-1 sm:flex-none')}
          />
          <select
            aria-label={T.filterByFormAriaLabel}
            className={SELECT}
            value={requirement ?? ''}
            onChange={(e) => setRequirement(e.target.value || null)}
          >
            <option value="">{T.allOption}</option>
            {requirements.map((r) => (
              <option key={r.id} value={r.id}>
                {r.name}
              </option>
            ))}
          </select>
        </div>
      </div>

      {shown.length === 0 ? (
        <Empty>
          {filtered && items.length > 0 ? TEXTS.common.noMatch : TEXTS.review.queueEmpty}
        </Empty>
      ) : (
        <>
          {(() => {
            const urgent = shown.filter(isUrgent);
            const later = shown.filter((i) => !isUrgent(i));
            return (
              <>
                {urgent.length > 0 && (
                  <section aria-label={T.urgentHeading(urgent.length)} className="space-y-2">
                    <h2 className="text-sm font-bold">{T.urgentHeading(urgent.length)}</h2>
                    <QueueList items={urgent} search={search} urgent />
                  </section>
                )}
                {later.length > 0 && (
                  <section aria-label={T.laterHeading(later.length)} className="space-y-2">
                    <h2 className="text-sm font-bold">{T.laterHeading(later.length)}</h2>
                    <QueueList items={later} search={search} />
                  </section>
                )}
              </>
            );
          })()}
        </>
      )}
    </Page>
  );
}

/** 締切が3日以内か過ぎた、または遅れて出された提出は「急ぎ」 */
const DAY_MS = 24 * 60 * 60 * 1000;
const URGENT_MS = 3 * DAY_MS;
function isUrgent(i: ReviewItem): boolean {
  if (i.late) return true;
  if (!i.stageDueAt) return false;
  return new Date(i.stageDueAt).getTime() - Date.now() < URGENT_MS;
}

/** 審査待ちの行の一覧。current の提出は強調する（審査の画面の左の一覧にも使う） */
export function QueueList({
  items,
  search,
  current,
  urgent = false,
}: {
  items: ReviewItem[];
  search: string;
  current?: string;
  /** 急ぎの区切りは「審査」を塗る。これからは枠だけ */
  urgent?: boolean;
}) {
  const now = Date.now();
  return (
    <ul className="divide-y overflow-hidden rounded-lg border">
      {items.map((i) => {
        const on = i.submissionId === current;
        const days = i.stageDueAt
          ? Math.ceil((new Date(i.stageDueAt).getTime() - now) / DAY_MS)
          : null;
        return (
          <li key={i.submissionId}>
            <Link
              to={`/review/submissions/${encodeURIComponent(i.submissionId)}${search}`}
              aria-current={on ? 'true' : undefined}
              className={cn(
                'hover:bg-muted/60 flex min-h-11 flex-wrap items-center gap-x-4 gap-y-2 px-3 py-3 transition-colors sm:grid sm:grid-cols-[minmax(0,2fr)_minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1fr)_auto]',
                on && 'bg-muted',
              )}
            >
              {/* スマホでは「団体・企画の名＋あと○日」「フォーム名」「段の進み」の3行にそろえる */}
              <span className="order-1 min-w-0 flex-1 break-words sm:order-none sm:flex-none">
                <span className="block font-bold">{i.participationName}</span>
                <span className="text-muted-foreground block text-sm">{i.organizationName}</span>
              </span>
              <span className="text-muted-foreground order-3 w-full text-sm break-words sm:order-none sm:w-auto sm:text-foreground">
                {i.requirementName}
              </span>
              <span className="order-4 flex items-center gap-2 text-sm sm:order-none">
                {i.stageCount > 0 && (
                  <span aria-hidden className="flex gap-1">
                    {Array.from({ length: i.stageCount }, (_, k) => (
                      <span
                        key={k}
                        className={cn(
                          'size-2.5 rounded-full',
                          k < i.stagePosition - 1 && 'bg-primary',
                          k === i.stagePosition - 1 && 'ring-primary bg-background ring-2',
                          k > i.stagePosition - 1 && 'bg-muted',
                        )}
                      />
                    ))}
                  </span>
                )}
                <span className="text-muted-foreground text-xs tabular-nums">
                  {T.stageLabelShort(i.stagePosition, i.stageCount)} {i.stageRoleName}
                </span>
              </span>
              <span className="order-2 ml-auto flex flex-col items-end gap-0.5 text-right sm:order-none sm:ml-0 sm:items-start sm:text-left">
                {days !== null && (
                  <span
                    className={cn('text-lg font-bold tabular-nums', days < 0 && 'text-destructive')}
                  >
                    {days < 0 ? T.overdueDays(-days) : days === 0 ? T.dueToday : T.dueInDays(days)}
                  </span>
                )}
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-muted-foreground text-xs tabular-nums">
                    {i.stageDueAt ? mdhm(i.stageDueAt) : ''}
                  </span>
                  {i.late && <StatusBadge tone="attention">{T.lateSubmittedBadge}</StatusBadge>}
                </span>
              </span>
              <span
                className={cn(
                  'hidden h-9 items-center justify-center rounded-md px-4 text-sm font-bold sm:inline-flex',
                  urgent
                    ? 'bg-primary text-primary-foreground'
                    : 'border-primary text-primary border',
                )}
              >
                {T.reviewAction}
              </span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}
