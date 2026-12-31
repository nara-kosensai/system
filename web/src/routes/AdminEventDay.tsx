import { useEffect, useState } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import {
  toast,
  Badge,
  Button,
  Input,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import {
  ApiError,
  progressApi,
  type ProgressData,
  type ProgressSlot,
  type VoteResults,
  type VoteRow,
} from '../api';
import { ErrorAlert, Page, PageHeader, Section } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { TEXTS } from '@/lib/texts';

const P = TEXTS.adminProgress;
const V = TEXTS.adminVotes;
const D = TEXTS.adminEventDay;

/** 当日の画面。遅延と投票を1つにまとめる（取れなかったものは null） */
export type AdminEventDayData = {
  progress: ProgressData | null;
  results: VoteResults | null;
};

/** 投票は、開いている間1分ごとに取り直す */
const REFRESH_MS = 60_000;
const PRESETS = [5, 10, 15, 30];

/** 開始時刻に遅れ分を足した時刻（HH:MM） */
function shifted(time: string, delay: number) {
  const [h, m] = time.split(':').map(Number);
  const total = h! * 60 + m! + delay;
  return `${Math.floor(total / 60) % 24}:${String(total % 60).padStart(2, '0')}`;
}

function SlotCard({ slot, onSaved }: { slot: ProgressSlot; onSaved: () => void }) {
  const [custom, setCustom] = useState('');
  const [saving, setSaving] = useState(false);

  const save = async (minutes: number) => {
    setSaving(true);
    try {
      await progressApi.set(slot.key, minutes);
      toast.success(
        minutes === 0 ? P.progressOnTime(slot.title) : P.progressDelayed(slot.title, minutes),
      );
      setCustom('');
      onSaved();
    } catch (e) {
      toast.error(e instanceof ApiError ? e.message : P.saveFailed);
    } finally {
      setSaving(false);
    }
  };

  const customMinutes = Number(custom);
  const customValid =
    custom !== '' && Number.isInteger(customMinutes) && customMinutes >= 0 && customMinutes <= 720;

  return (
    <li className="space-y-3 rounded-lg border bg-card p-3">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="font-medium">{slot.title}</p>
          <p className="text-sm text-muted-foreground tabular-nums">
            {P.slotTimeRange(slot.venue, slot.startTime, slot.endTime)}
          </p>
        </div>
        {slot.delayMinutes > 0 ? (
          <Badge className="shrink-0 tabular-nums">
            {slot.delayMinutes}
            {P.delayedBadge}
            <span className="sr-only">
              {P.shiftedStart(shifted(slot.startTime, slot.delayMinutes))}
            </span>
          </Badge>
        ) : (
          <Badge variant="secondary" className="shrink-0">
            {P.onTimeBadge}
          </Badge>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        {PRESETS.map((m) => (
          <Button
            key={m}
            size="sm"
            variant={slot.delayMinutes === m ? 'default' : 'outline'}
            disabled={saving}
            onClick={() => void save(m)}
          >
            {P.minutesPreset(m)}
          </Button>
        ))}
        <Button
          size="sm"
          variant="outline"
          disabled={saving || slot.delayMinutes === 0}
          onClick={() => void save(0)}
        >
          {P.onTimeBadge}
        </Button>
      </div>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (customValid) void save(customMinutes);
        }}
      >
        <Input
          type="number"
          inputMode="numeric"
          min={0}
          max={720}
          step={1}
          value={custom}
          onChange={(e) => setCustom(e.target.value)}
          placeholder={P.minutesInputPlaceholder}
          aria-label={P.delayMinutesAria(slot.title)}
          className="w-32"
        />
        <Button type="submit" size="sm" disabled={saving || !customValid}>
          {TEXTS.common.register}
        </Button>
      </form>
    </li>
  );
}

function DelaySections({ progress, onSaved }: { progress: ProgressData; onSaved: () => void }) {
  const days = [...new Set(progress.slots.map((s) => s.date))].map((date) => ({
    date,
    label: progress.slots.find((s) => s.date === date)!.dateLabel,
    slots: progress.slots.filter((s) => s.date === date),
  }));
  return (
    <>
      {days.map((day) => (
        <Section key={day.date} title={D.delaySection(day.label)} aside={mdhm(progress.fetchedAt)}>
          <ul className="space-y-2">
            {day.slots.map((slot) => (
              <SlotCard key={slot.key} slot={slot} onSaved={onSaved} />
            ))}
          </ul>
        </Section>
      ))}
    </>
  );
}

function VoteTable({
  title,
  rows,
  voters,
  showOrg,
}: {
  title: string;
  rows: VoteRow[];
  voters: number;
  showOrg: boolean;
}) {
  return (
    <Section title={title} aside={TEXTS.adminVotes.voterCount(voters)}>
      <Table stack>
        <TableHeader>
          <TableRow>
            <TableHead className="w-16 text-right">{TEXTS.adminVotes.rank}</TableHead>
            <TableHead>{V.candidateCol}</TableHead>
            {showOrg && <TableHead>{TEXTS.common.backOrgs}</TableHead>}
            <TableHead>{V.placeCol}</TableHead>
            <TableHead className="w-20 text-right">{V.voteCountCol}</TableHead>
            <TableHead className="w-20 text-right">{TEXTS.adminVotes.voteRate}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow
              key={row.id}
              className={row.votes === 0 ? 'text-muted-foreground' : undefined}
            >
              <TableCell data-label={TEXTS.adminVotes.rank} className="text-right tabular-nums">
                {row.rank ?? '–'}
              </TableCell>
              <TableCell data-label={V.candidateCol} className="font-medium">
                {row.name}
              </TableCell>
              {showOrg && <TableCell data-label={TEXTS.common.backOrgs}>{row.org}</TableCell>}
              <TableCell data-label={V.placeCol}>{row.location}</TableCell>
              <TableCell data-label={V.voteCountCol} className="text-right tabular-nums">
                {row.votes}
              </TableCell>
              <TableCell data-label={TEXTS.adminVotes.voteRate} className="text-right tabular-nums">
                {voters > 0 ? `${((row.votes / voters) * 100).toFixed(1)}%` : '–'}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Section>
  );
}

export function AdminEventDay() {
  const { progress, results } = useLoaderData<AdminEventDayData>();
  const revalidator = useRevalidator();

  useEffect(() => {
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') void revalidator.revalidate();
    }, REFRESH_MS);
    return () => clearInterval(timer);
  }, [revalidator]);

  return (
    <Page wide>
      <PageHeader title={D.title} note={D.note} refresh />
      {progress ? (
        <DelaySections progress={progress} onSaved={() => void revalidator.revalidate()} />
      ) : (
        <ErrorAlert>{D.delayError}</ErrorAlert>
      )}
      {results ? (
        <>
          <VoteTable
            title={D.shopsSection}
            rows={results.shops}
            voters={results.shopVoters}
            showOrg
          />
          <VoteTable
            title={D.exhibitsSection}
            rows={results.exhibitions}
            voters={results.exhibitionVoters}
            showOrg={false}
          />
        </>
      ) : (
        <ErrorAlert>{D.voteError}</ErrorAlert>
      )}
    </Page>
  );
}
