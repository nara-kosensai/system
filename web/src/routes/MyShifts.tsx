import { CalendarPlus, MapPin } from 'lucide-react';
import { useState } from 'react';
import { Link, useLoaderData } from 'react-router';
import {
  ackShiftChanges,
  type MyShiftChange,
  type MyShifts as MyShiftsData,
  type ShiftChangeAt,
} from '../api';
import { buildIcs, downloadText } from '../lib/ics';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { PostLink } from '@/components/PostLink';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, cn } from '@kosensai/ui';
import { dateKey, hm, hoursLabel, md, mdhm, mdRange, minutesBetween } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.myShifts;

/** 公開後に変わった予定。「確認」を押すまで、いちばん上に残す（22-FR-65） */
function Changes({ changes, onAck }: { changes: MyShiftChange[]; onAck: () => void }) {
  const { run, pending, error } = useAction();
  const line = (s: ShiftChangeAt) => `${mdRange(s.startsAt, s.endsAt)} ${s.post}`;
  return (
    <section
      aria-label={TEXTS.myShifts.changeShift}
      className="border-warning bg-warning-soft space-y-3 rounded-xl border p-4"
    >
      <h2 className="font-semibold">{TEXTS.myShifts.changeShift}</h2>
      <ul className="space-y-2">
        {changes.map((c) => (
          <li key={c.id} className="tabular-nums">
            {c.before && (
              <p className="text-muted-foreground text-sm">
                {c.after ? TEXTS.myShifts.before : TEXTS.myShifts.cancelled}：
                <s>{line(c.before)}</s>
              </p>
            )}
            {c.after && (
              <p className="font-medium">
                {c.before ? TEXTS.myShifts.after : TEXTS.myShifts.added}：{line(c.after)}
              </p>
            )}
          </li>
        ))}
      </ul>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <Button
        className="w-full"
        disabled={pending}
        onClick={() =>
          void run(() => ackShiftChanges(changes.map((c) => c.id)), { onSuccess: onAck })
        }
      >
        {TEXTS.common.confirm}
      </Button>
    </section>
  );
}

export function MyShifts({
  data,
  markedPosts: marked,
}: { data?: MyShiftsData; markedPosts?: number[] } = {}) {
  const loaded = useLoaderData<MyShiftsData & { markedPosts?: number[] }>();
  const { shifts, publishedAt, changes = [] } = data ?? loaded;
  const markedPosts = marked ?? loaded.markedPosts ?? [];
  const [acked, setAcked] = useState<number[]>([]);
  const open = changes.filter((c) => !acked.includes(c.id));
  const now = Date.now();
  const isPast = (s: { endsAt: string }) => new Date(s.endsAt).getTime() <= now;
  const next = shifts.find((s) => !isPast(s));
  const days = [...new Set(shifts.map((s) => dateKey(s.startsAt)))];
  const totalMin = shifts.reduce((n, s) => n + minutesBetween(s.startsAt, s.endsAt), 0);

  return (
    <Page>
      <PageHeader title={T.myShiftsTitle} />
      {open.length > 0 && (
        <Changes
          changes={open}
          onAck={() => setAcked((ids) => [...ids, ...open.map((c) => c.id)])}
        />
      )}
      {shifts.length === 0 ? (
        <Notice kind="info">{T.shiftsUnpublished}</Notice>
      ) : (
        <>
          {next && (
            <section
              aria-label={TEXTS.common.nextShift}
              className="bg-primary text-primary-foreground space-y-3 rounded-xl p-5"
            >
              <div>
                <p className="text-sm">{T.nextShiftLabel(md(next.startsAt))}</p>
                <p className="text-3xl leading-tight font-bold tabular-nums">
                  {hm(next.startsAt)}–{hm(next.endsAt)}
                </p>
                <p className="mt-1 text-xl font-semibold break-words">{next.post}</p>
                <p className="text-sm">{next.department}</p>
              </div>
              {markedPosts.includes(next.postId) && (
                <Button asChild variant="outline" className="text-foreground w-full">
                  <Link to={`/staff/map?post=${next.postId}`}>
                    <MapPin aria-hidden />
                    {T.mapLink}
                  </Link>
                </Button>
              )}
            </section>
          )}
          <p className="text-muted-foreground text-sm">
            {T.totalLabel} {shifts.length}
            {T.slotsPrefix}
            {hoursLabel(totalMin)}
            {publishedAt && T.updatedAt(mdhm(publishedAt))}
          </p>
          {days.map((day) => (
            <Card key={day} className="gap-2 py-4">
              <CardHeader className="px-4">
                <CardTitle className="text-base">{md(day)}</CardTitle>
              </CardHeader>
              <CardContent className="px-4">
                <ul className="divide-y">
                  {shifts
                    .filter((s) => dateKey(s.startsAt) === day)
                    .map((s) => (
                      <li
                        key={s.slotId}
                        className={cn(
                          'flex items-center justify-between gap-3 py-2',
                          isPast(s) && 'opacity-50',
                        )}
                      >
                        <span className="flex shrink-0 items-center gap-2 text-lg font-medium tabular-nums">
                          {hm(s.startsAt)}–{hm(s.endsAt)}
                          {s === next && <Badge>{T.nextBadge}</Badge>}
                        </span>
                        <span className="min-w-0 text-right text-sm">
                          <PostLink postId={s.postId} name={s.post} markedPosts={markedPosts} />
                          <span className="text-muted-foreground block text-xs">
                            {s.department}
                          </span>
                        </span>
                      </li>
                    ))}
                </ul>
              </CardContent>
            </Card>
          ))}
          <Button
            variant="outline"
            className="w-full sm:w-fit"
            onClick={() => downloadText('my-shifts.ics', buildIcs(shifts), 'text/calendar')}
          >
            <CalendarPlus className="size-4" aria-hidden />
            {T.addToCalendar}
          </Button>
        </>
      )}
    </Page>
  );
}
