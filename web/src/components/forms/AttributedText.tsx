import { cn } from '@kosensai/ui';
import { authorKeyOf, authorsOf, type TextSegment } from '@/lib/reviewDrafts';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsAttributedText;

/** 書いた人の色（人の数の順に使う。色だけに頼らず、凡例に名前を出す） */
const TONES = [
  'bg-sky-100 dark:bg-sky-900/50',
  'bg-amber-100 dark:bg-amber-900/50',
  'bg-emerald-100 dark:bg-emerald-900/50',
  'bg-rose-100 dark:bg-rose-900/50',
  'bg-violet-100 dark:bg-violet-900/50',
  'bg-lime-100 dark:bg-lime-900/50',
];

/** 書いた人が二人以上のときだけ色を分ける（一人だけなら色は付けない） */
function useTones(segments: TextSegment[]) {
  const authors = authorsOf(segments);
  const multi = authors.length > 1;
  const toneOf = (s: TextSegment): string | undefined => {
    if (!multi) return undefined;
    const i = authors.findIndex((a) => a.key === authorKeyOf(s));
    return TONES[i % TONES.length];
  };
  return { authors, multi, toneOf };
}

/**
 * 文を、書いた人ごとに分けて出す（審査の下書き・公開済みのコメント・判断の理由）。
 * 各部分に title と読み上げ用の名前を付ける。自分の部分は「自分」。
 */
export function AttributedText({
  segments,
  text,
  className,
}: {
  /** 部分ごとの書いた人（つなぐと text と同じになる） */
  segments: TextSegment[];
  /** segments がないときの本文 */
  text: string;
  className?: string;
}) {
  const { toneOf } = useTones(segments);
  if (segments.length === 0) {
    return <span className={cn('break-words whitespace-pre-wrap', className)}>{text}</span>;
  }
  return (
    <span className={cn('break-words whitespace-pre-wrap', className)}>
      {segments.map((s, i) => {
        const who = s.mine ? `${s.name}${TEXTS.reviewDrafts.mine}` : s.name;
        return (
          <span key={i} title={who} className={cn('rounded-sm', toneOf(s))}>
            <span className="sr-only">{T.authorPartNote(who)}</span>
            {s.text}
          </span>
        );
      })}
    </span>
  );
}

/** 書いた人の凡例（二人以上のときだけ出す） */
export function AuthorLegend({ segments }: { segments: TextSegment[] }) {
  const { authors, multi, toneOf } = useTones(segments);
  if (!multi) return null;
  return (
    <ul
      aria-label={TEXTS.reviewDrafts.author}
      className="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-xs"
    >
      {authors.map((a) => {
        const sample = segments.find((s) => authorKeyOf(s) === a.key);
        return (
          <li key={a.key} className="flex items-center gap-1 break-all">
            <span
              aria-hidden
              className={cn(
                'inline-block size-3 shrink-0 rounded-sm border',
                sample && toneOf(sample),
              )}
            />
            {a.name}
            {a.mine && TEXTS.reviewDrafts.mine}
          </li>
        );
      })}
    </ul>
  );
}
