import { Check } from 'lucide-react';
import { cn, focusVisibleRing } from '../lib/cn';

export type StepperStep = {
  id: string;
  label: string;
  /** 済んだ段（印を付ける） */
  done?: boolean;
  /** 直すところがある段 */
  invalid?: boolean;
  disabled?: boolean;
};

export type StepperProps = {
  steps: StepperStep[];
  /** 今の段の id */
  current: string;
  /** 段を選んだとき。省けば、選べない表示だけになる */
  onSelect?: (id: string) => void;
  /** 読み上げ用の名前（例: 作成の進み具合） */
  label: string;
  className?: string;
};

/**
 * 順に進める画面の進捗。上に「2 / 3 名前」と棒、下に段の一覧を出す。
 * 狭い画面では段の一覧を出さず、番号と名前と棒だけにする。
 */
export function Stepper({ steps, current, onSelect, label, className }: StepperProps) {
  const index = Math.max(
    0,
    steps.findIndex((s) => s.id === current),
  );
  const now = steps[index];
  if (!now) return null;
  return (
    <nav aria-label={label} data-slot="stepper" className={cn('space-y-3', className)}>
      <p className="text-sm font-medium sm:sr-only">
        <span className="tabular-nums">
          {index + 1} / {steps.length}
        </span>{' '}
        {now.label}
      </p>
      <div
        role="progressbar"
        aria-label={label}
        aria-valuemin={1}
        aria-valuemax={steps.length}
        aria-valuenow={index + 1}
        aria-valuetext={`${index + 1} / ${steps.length} ${now.label}`}
        className="bg-muted h-2 overflow-hidden rounded-full"
      >
        <div
          className="bg-primary h-full rounded-full transition-[width] motion-reduce:transition-none"
          style={{ width: `${((index + 1) / steps.length) * 100}%` }}
        />
      </div>
      <ol className="hidden gap-2 sm:flex">
        {steps.map((s, i) => {
          const active = i === index;
          const body = (
            <>
              <span
                aria-hidden
                className={cn(
                  'flex size-6 shrink-0 items-center justify-center rounded-full border text-xs tabular-nums',
                  (active || s.done) && 'border-primary bg-primary text-primary-foreground',
                  s.invalid && 'border-destructive bg-background text-destructive',
                )}
              >
                {s.invalid ? '!' : s.done && !active ? <Check className="size-4" /> : i + 1}
              </span>
              <span className="min-w-0 truncate">{s.label}</span>
              {s.invalid && <span className="sr-only">（入力に不足）</span>}
              {s.done && !s.invalid && <span className="sr-only">（入力済み）</span>}
            </>
          );
          const cls = cn(
            'flex min-h-11 w-full min-w-0 items-center gap-2 rounded-md px-2 text-left text-sm',
            active ? 'text-foreground font-bold' : 'text-text-2',
          );
          return (
            <li key={s.id} className="min-w-0 flex-1" aria-current={active ? 'step' : undefined}>
              {onSelect ? (
                <button
                  type="button"
                  disabled={s.disabled}
                  onClick={() => onSelect(s.id)}
                  className={cn(
                    cls,
                    'hover:bg-muted disabled:pointer-events-none disabled:opacity-50',
                    focusVisibleRing,
                  )}
                >
                  {body}
                </button>
              ) : (
                <span className={cls}>{body}</span>
              )}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
