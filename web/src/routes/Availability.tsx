import { AvailabilityHours, TYPE_LABEL, TYPE_STYLE } from '@/components/AvailabilityHours';
import { useConfirm } from '@/components/ConfirmDialog';
import { ActionBar } from '@/components/ActionBar';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { Badge, Button, cn } from '@kosensai/ui';
import { dateKey, fmtDateTime, hm, md } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';

import { useEffect, useMemo, useState } from 'react';
import { useBlocker, useLoaderData, useParams, useRevalidator } from 'react-router';
import { adminAvailabilityApi, availabilityApi, type AvailabilityData } from '../api';
import { paint, rowOf, type PaintEntry } from '../lib/paint';
import { hourCells } from '../lib/slotCells';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.availability;

const toEntries = (d: AvailabilityData): PaintEntry[] =>
  d.entries.map((e) => ({
    type: e.type,
    departmentId: e.departmentId,
    start: new Date(e.startsAt).getTime(),
    end: new Date(e.endsAt).getTime(),
  }));
const sameEntries = (a: PaintEntry[], b: PaintEntry[]) => {
  const key = (e: PaintEntry) => `${e.type}|${e.departmentId}|${e.start}|${e.end}`;
  return a.map(key).sort().join() === b.map(key).sort().join();
};

/** 提出の前に、日ごとの入れない時間と入りたい時間を示す（22-FR-63） */
function Review({
  days,
  entries,
  deptName,
  onDay,
}: {
  days: string[];
  entries: PaintEntry[];
  deptName: (id: number | null) => string;
  onDay: (day: string) => void;
}) {
  const span = (e: PaintEntry) => `${hm(e.start)}–${hm(e.end)}`;
  return (
    <ul className="max-w-2xl divide-y rounded-lg border">
      {days.map((d) => {
        const mine = entries
          .filter((e) => dateKey(e.start) === d && e.type !== 'ok')
          .sort((a, b) => a.start - b.start);
        return (
          <li key={d} className="flex items-start gap-2 px-4 py-3">
            <div className="min-w-0 flex-1 space-y-1">
              <p className="font-semibold">{md(d)}</p>
              {mine.length === 0 && (
                <p className="text-muted-foreground text-sm">{TEXTS.availability.allDay}</p>
              )}
              {mine.map((e) => (
                <p key={`${e.type}${e.departmentId}${e.start}`} className="text-sm tabular-nums">
                  {e.type === 'ng'
                    ? T.unavailableSpanLine(span(e))
                    : `◎ ${span(e)} ${deptName(e.departmentId)}`}
                </p>
              ))}
            </div>
            <Button
              variant="outline"
              size="sm"
              aria-label={T.editDayAria(md(d))}
              onClick={() => onDay(d)}
            >
              {T.editButton}
            </Button>
          </li>
        );
      })}
    </ul>
  );
}

export function Availability({ data: given }: { data?: AvailabilityData } = {}) {
  const loaded = useLoaderData<AvailabilityData & { userName?: string }>();
  const data: AvailabilityData & { userName?: string } = given ?? loaded;
  // /admin/people/:userId?tab=availability では、管理者が受付期間に関係なく代理で入力する
  const { userId } = useParams();
  const proxyFor = userId ? Number(userId) : null;
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [saved, setSaved] = useState(() => toEntries(data));
  const [entries, setEntries] = useState(saved);
  const dirty = !sameEntries(entries, saved);
  const editable = proxyFor !== null || data.open;

  const submitted = !!data.submittedAt;
  const toDto = (list: PaintEntry[]) =>
    list.map((e) => ({
      type: e.type,
      departmentId: e.departmentId,
      startsAt: new Date(e.start).toISOString(),
      endsAt: new Date(e.end).toISOString(),
    }));

  // 提出済みの人は、操作の1秒後に自動で保存する。失敗したときは保存ボタンで再送できる
  const [autoState, setAutoState] = useState<'idle' | 'saving' | 'saved' | 'failed'>('idle');
  useEffect(() => {
    if (!dirty || !submitted || !editable) return;
    const snapshot = entries;
    const t = setTimeout(() => {
      setAutoState('saving');
      const call =
        proxyFor !== null
          ? adminAvailabilityApi.save(proxyFor, toDto(snapshot))
          : availabilityApi.save(toDto(snapshot));
      call.then(
        () => {
          setSaved(snapshot);
          setAutoState('saved');
        },
        () => setAutoState('failed'),
      );
    }, 1000);
    return () => clearTimeout(t);
  }, [entries, dirty, submitted, editable, proxyFor]);

  // 未提出の人は、入力途中の内容を端末に一時保存して、開き直したときに続きから再開できるようにする
  const draftKey = `availability-draft:${proxyFor ?? 'me'}`;
  const [draft, setDraft] = useState<PaintEntry[] | null>(null);
  useEffect(() => {
    if (submitted || !editable) return;
    try {
      const raw = localStorage.getItem(draftKey);
      const parsed = raw ? (JSON.parse(raw) as PaintEntry[]) : null;
      if (parsed && parsed.length > 0 && !sameEntries(parsed, saved)) setDraft(parsed);
    } catch {
      /* 端末に保存できない環境では何もしない */
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    if (submitted || !dirty) return;
    try {
      localStorage.setItem(draftKey, JSON.stringify(entries));
    } catch {
      /* 同上 */
    }
  }, [entries, dirty, submitted, draftKey]);

  // タブを閉じるとき・画面内で別のページへ移るときの、未保存の確認
  useEffect(() => {
    if (!dirty) return;
    const h = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', h);
    return () => window.removeEventListener('beforeunload', h);
  }, [dirty]);
  const blocker = useBlocker(dirty);
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    void confirm({
      title: T.unsavedChangesTitle,
      description: T.unsavedChangesBody,
      confirmLabel: T.discardAndMove,
      cancelLabel: T.stayHere,
      destructive: true,
    }).then((ok) => (ok ? blocker.proceed() : blocker.reset()));
  }, [blocker, confirm]);

  // シフト枠のある日を表示対象にする。入力済みの日も落とさない。
  const shifts = useMemo(() => {
    type Spans = Map<number, { start: number; end: number }[]>;
    const m = new Map<string, Spans>();
    for (const s of data.slots) {
      const start = new Date(s.startsAt).getTime();
      const key = dateKey(start);
      const byDept: Spans = m.get(key) ?? new Map<number, { start: number; end: number }[]>();
      byDept.set(s.departmentId, [
        ...(byDept.get(s.departmentId) ?? []),
        { start, end: new Date(s.endsAt).getTime() },
      ]);
      m.set(key, byDept);
    }
    return m;
  }, [data.slots]);
  // 調整の対象日（部門・持ち場の設定で決まる）。対象外の日は出さない
  const days = data.days;
  const [day, setDay] = useState(days[0] ?? '');
  const current = days.includes(day) ? day : (days[0] ?? '');

  // 受付が終わった部門の希望は変えられない。「入れない」は、どれかの部門が受付中なら変えられる
  const lockedDept = (d: { open: boolean }) => !editable || (proxyFor === null && !d.open);
  const rowLocked = (row: number | null) => {
    const dept = data.departments.find((d) => d.id === row);
    return dept ? lockedDept(dept) : !editable;
  };

  // 初めて出すときは、日を順に進み、最後に確かめてから提出する。提出後と代理の入力は、日を選んで直す
  const wizard = !submitted && editable && proxyFor === null;
  const [reviewing, setReviewing] = useState(false);
  const review = wizard && reviewing;
  const index = days.indexOf(current);
  const step = (n: number) => {
    setReviewing(n >= days.length);
    if (days[n]) setDay(days[n]);
    window.scrollTo({ top: 0 });
  };

  // 枠の外にある入力（以前の自由な塗り方の名残など）。マスに出ないので、ここで見せて消せるようにする
  const dayShifts = shifts.get(current) ?? new Map<number, { start: number; end: number }[]>();
  const offGrid = entries
    .filter((e) => dateKey(e.start) === current)
    .filter((e) => {
      const spans = hourCells(
        rowOf(e) === null ? [...dayShifts.values()].flat() : (dayShifts.get(e.departmentId!) ?? []),
      );
      return !spans.some((s) => s.start < e.end && e.start < s.end);
    })
    .sort((a, b) => a.start - b.start);
  const deptName = (id: number | null) =>
    id === null ? T.allDepartmentsLabel : (data.departments.find((d) => d.id === id)?.name ?? '?');

  const save = () =>
    run(
      async () => {
        const dto = toDto(entries);
        if (proxyFor !== null) await adminAvailabilityApi.save(proxyFor, dto);
        else await availabilityApi.save(dto);
        setSaved(entries);
        setAutoState('idle');
        try {
          localStorage.removeItem(draftKey);
        } catch {
          /* 同上 */
        }
      },
      {
        success: submitted ? T.savedToast : T.submittedToast,
        onSuccess: () => void revalidate(),
      },
    );

  const periodGroups = [
    ...data.departments
      .reduce((m, d) => {
        const key = `${d.open}|${d.opensAt}|${d.closesAt}`;
        const g = m.get(key);
        if (g) g.names += T.departmentBullet(d.name);
        else
          m.set(key, {
            key,
            names: d.name,
            open: d.open,
            opensAt: d.opensAt,
            closesAt: d.closesAt,
          });
        return m;
      }, new Map<string, { key: string; names: string; open: boolean; opensAt: string | null; closesAt: string | null }>())
      .values(),
  ];

  return (
    <Page wide>
      <PageHeader
        title={
          proxyFor === null ? T.availabilityTitle : T.userAvailabilityTitle(data.userName ?? '')
        }
        badges={proxyFor !== null && <Badge variant="outline">{T.proxyEntryBadge}</Badge>}
      />
      {/* 受付期間は、部門ごとに同じなら1行にまとめる。対象日は下の日付ボタンで分かるので出さない */}
      <ul className="text-muted-foreground text-sm">
        {periodGroups.map((g) => (
          <li key={g.key}>
            {periodGroups.length > 1 && <span className="text-foreground">{g.names}：</span>}
            {g.open
              ? T.deadlineLine(fmtDateTime(g.closesAt))
              : T.receptionOutsideLine(fmtDateTime(g.opensAt), fmtDateTime(g.closesAt))}
          </li>
        ))}
        {data.submittedAt && <li>{T.lastSavedLine(fmtDateTime(data.submittedAt))}</li>}
      </ul>
      {!editable && <Notice kind="info" title={TEXTS.availability.outsidePeriod} />}
      {editable && proxyFor === null && data.departments.some((d) => !d.open) && (
        <Notice kind="info">
          {T.receptionEndedNotice(
            data.departments
              .filter((d) => !d.open)
              .map((d) => d.name)
              .join('、'),
          )}
        </Notice>
      )}
      {data.departments.length === 0 ? (
        <Notice kind="info">{T.noInputNeeded}</Notice>
      ) : days.length === 0 ? (
        <Notice kind="info">{T.scheduleNotSetNotice}</Notice>
      ) : (
        <>
          {draft && (
            <Notice kind="info" title={TEXTS.availability.unsavedInput}>
              <div className="flex flex-wrap gap-2 pt-1">
                <Button
                  size="sm"
                  onClick={() => {
                    setEntries(draft);
                    setDraft(null);
                  }}
                >
                  {TEXTS.availability.continue}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    try {
                      localStorage.removeItem(draftKey);
                    } catch {
                      /* 同上 */
                    }
                    setDraft(null);
                  }}
                >
                  {TEXTS.common.delete}
                </Button>
              </div>
            </Notice>
          )}
          <div className="flex flex-wrap items-center gap-2">
            {days.map((d) => (
              <Button
                key={d}
                variant={d === current && !review ? 'default' : 'outline'}
                aria-pressed={d === current && !review}
                onClick={() => step(days.indexOf(d))}
              >
                {md(d)}
                {entries.some((e) => dateKey(e.start) === d) && ' ●'}
              </Button>
            ))}
          </div>

          {review ? (
            <Review
              days={days}
              entries={entries}
              deptName={deptName}
              onDay={(d) => step(days.indexOf(d))}
            />
          ) : (
            <AvailabilityHours
              departments={data.departments.map((d) => ({
                row: d.id,
                label: d.name,
                locked: lockedDept(d),
              }))}
              ngLocked={!editable}
              entries={entries}
              shifts={dayShifts}
              onChange={setEntries}
            />
          )}

          {!review && offGrid.length > 0 && (
            <div className="space-y-1">
              <p className="text-muted-foreground text-xs">{T.offGridHeading}</p>
              <ul className="flex flex-wrap gap-2">
                {offGrid.map((e) => (
                  <li
                    key={`${e.type}-${e.departmentId}-${e.start}`}
                    className={cn(
                      'flex items-center gap-1 rounded border px-2 py-1 text-xs',
                      TYPE_STYLE[e.type],
                    )}
                  >
                    {TYPE_LABEL[e.type]}
                    {T.separatorDot}
                    {deptName(rowOf(e))} {hm(e.start)}–{hm(e.end)}
                    {editable && !rowLocked(rowOf(e)) && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        className="ml-1 font-bold"
                        aria-label={T.removeOffGridAria(hm(e.start), hm(e.end))}
                        onClick={() => setEntries(paint(entries, rowOf(e), e, null))}
                      >
                        ×
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {error && <ErrorAlert>{error}</ErrorAlert>}
          <ActionBar className="flex items-center gap-2 space-y-0">
            <span className="min-w-0 flex-1 text-sm" role="status">
              {wizard ? (
                review ? (
                  TEXTS.common.confirm
                ) : (
                  T.dayProgress(index + 1, days.length)
                )
              ) : autoState === 'failed' && dirty ? (
                <span className="text-destructive font-medium">{TEXTS.common.saveFailed}</span>
              ) : !submitted ? (
                T.notSubmittedLabel
              ) : dirty ? (
                <span className="text-muted-foreground">{T.savingStatus}</span>
              ) : (
                TEXTS.availability.saved
              )}
            </span>
            {wizard && (index > 0 || review) && (
              <Button
                variant="outline"
                disabled={pending}
                onClick={() => step(review ? days.length - 1 : index - 1)}
              >
                {T.previousButton}
              </Button>
            )}
            {wizard && !review && (
              <Button onClick={() => step(index + 1)}>
                {index === days.length - 1 ? TEXTS.common.confirm : TEXTS.common.next}
              </Button>
            )}
            {(review || (editable && !wizard && !submitted)) && (
              <Button disabled={pending} onClick={() => void save()}>
                {pending ? T.submittingButton : TEXTS.common.submit}
              </Button>
            )}
            {submitted && dirty && autoState === 'failed' && (
              <Button disabled={pending} onClick={() => void save()}>
                {TEXTS.common.save}
              </Button>
            )}
          </ActionBar>
        </>
      )}
    </Page>
  );
}
