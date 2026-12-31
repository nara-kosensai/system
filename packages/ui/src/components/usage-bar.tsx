import { cn } from '../lib/cn';

export type UsageSegment = {
  /** 額（円）。合計の中でのこの分の幅になる */
  value: number;
  /** used は確定した分（緑）、pending は見込み（橙） */
  tone: 'used' | 'pending';
};

/**
 * 使用の帯。確定した分（緑）と見込み（橙）を、合計に対する幅で並べる。
 * 合計が 0 のときは空の帯。ラベルは持たない（呼び出す側が文で出す）。
 */
export function UsageBar({
  total,
  segments,
  className,
}: {
  total: number;
  segments: UsageSegment[];
  className?: string;
}) {
  const pct = (n: number) => (total > 0 ? Math.min(100, Math.max(0, (n / total) * 100)) : 0);
  return (
    <div
      data-slot="usage-bar"
      className={cn('bg-muted flex h-2 w-full overflow-hidden rounded-full', className)}
      aria-hidden="true"
    >
      {segments.map((s) => (
        <div
          key={s.tone}
          data-tone={s.tone}
          className={cn('h-full', s.tone === 'used' ? 'bg-emerald-600' : 'bg-amber-600')}
          style={{ width: `${pct(s.value)}%` }}
        />
      ))}
    </div>
  );
}
