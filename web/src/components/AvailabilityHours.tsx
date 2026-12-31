import { Button, cn } from '@kosensai/ui';
import { hm } from '@/lib/datetime';
import { paint, type AvailabilityType, type PaintEntry } from '../lib/paint';
import { cellState, hourCells, type Span } from '../lib/slotCells';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.availabilityHours;

export const TYPE_STYLE: Record<AvailabilityType, string> = {
  ng: 'border-destructive bg-assertive-soft text-destructive',
  want: 'border-success bg-success/15 text-text-success',
  ok: 'border-input bg-muted',
};
export const TYPE_LABEL: Record<AvailabilityType, string> = {
  ng: T.typeNg,
  want: T.typeWant,
  ok: T.typeOk,
};
const typeOf = (row: number | null): AvailabilityType => (row === null ? 'ng' : 'want');

/**
 * 1日分の希望入力。1時間ごとの行に「× 入れない」（全部門共通）と、部門ごとの「◎ 入りたい」を置く。
 * どちらも押していない行は「入れる」。部門が多いときは、ボタンを折り返す（横スクロールしない）。
 */
export function AvailabilityHours({
  departments,
  ngLocked,
  entries,
  shifts,
  onChange,
}: {
  departments: { row: number; label: string; locked: boolean }[];
  ngLocked: boolean;
  entries: PaintEntry[];
  /** 部門ごとのその日のシフト枠 */
  shifts: Map<number, Span[]>;
  onChange: (next: PaintEntry[]) => void;
}) {
  const hours = hourCells([...shifts.values()].flat());
  const has = new Map(
    departments.map((d) => [
      d.row,
      new Set(hourCells(shifts.get(d.row) ?? []).map((c) => c.start)),
    ]),
  );
  const active = departments.filter((d) => has.get(d.row)!.size > 0);
  const single = active.length === 1;
  const state = (row: number | null, cell: Span) => cellState(entries, row, typeOf(row), cell);
  const set = (row: number | null, cell: Span, on: boolean, base = entries) =>
    paint(base, row, cell, on ? typeOf(row) : null);

  if (hours.length === 0)
    return <p className="text-muted-foreground py-6 text-center text-sm">{T.noSlotLabel}</p>;

  const allNg = hours.every((c) => state(null, c) === 'on');
  const choice = (row: number | null, cell: Span, text: string, label: string, locked: boolean) => {
    const s = state(row, cell);
    const blocked = row !== null && state(null, cell) === 'on';
    return (
      <Button
        key={String(row)}
        variant="outline"
        disabled={locked || blocked}
        aria-pressed={s === 'on'}
        aria-label={`${hm(cell.start)}–${hm(cell.end)} ${label}${s === 'partial' ? T.partialNote : ''}`}
        className={cn(
          'h-11 min-w-0 flex-1 basis-28 rounded-lg px-2 sm:h-11',
          s !== 'off' && !blocked && TYPE_STYLE[typeOf(row)],
          s === 'partial' && 'border-dashed',
        )}
        onClick={() => onChange(set(row, cell, s !== 'on'))}
      >
        <span className="truncate">
          {text}
          {s === 'partial' && T.partialNote}
        </span>
      </Button>
    );
  };

  return (
    <div className="max-w-2xl space-y-2">
      <Button
        variant="outline"
        aria-pressed={allNg}
        disabled={ngLocked}
        className={cn('w-full rounded-lg sm:w-auto', allNg && TYPE_STYLE.ng)}
        onClick={() => onChange(hours.reduce((acc, c) => set(null, c, !allNg, acc), entries))}
      >
        {T.unavailableAllDay}
      </Button>
      <ul className="divide-y rounded-lg border">
        {hours.map((cell) => {
          const mine = active.filter((d) => has.get(d.row)!.has(cell.start));
          const none = [null, ...mine.map((d) => d.row)].every((r) => state(r, cell) === 'off');
          return (
            <li key={cell.start} className="flex items-center gap-2 px-3 py-1.5">
              <div className="w-12 shrink-0 text-sm">
                <p className="font-semibold tabular-nums">{hm(cell.start)}</p>
                <p className="text-muted-foreground min-h-4 text-xs">{none && T.typeOk}</p>
              </div>
              <div className="flex min-w-0 flex-1 flex-wrap gap-1.5">
                {choice(null, cell, T.unavailableLabel, T.typeNg, ngLocked)}
                {mine.map((d) =>
                  choice(
                    d.row,
                    cell,
                    single ? T.wantsToJoinChoice : `◎ ${d.label}`,
                    T.wantsToJoinAria(d.label),
                    d.locked,
                  ),
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
