import type { ReactNode } from 'react';
import { cn } from '@kosensai/ui';

/**
 * 一覧の絞り込みの行（検索欄・部門や日付のセレクト・件数）。
 * スマホでは2列に折り返し、検索欄は1行ぶん使う。件数は count に渡す（「12 / 100 人」など）。
 */
export function FilterBar({
  children,
  count,
  className,
}: {
  children: ReactNode;
  count?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        'grid grid-cols-2 items-center gap-2 sm:flex sm:flex-wrap sm:gap-3 print:hidden',
        className,
      )}
    >
      {children}
      {count != null && (
        <span className="text-muted-foreground col-span-2 text-sm tabular-nums">{count}</span>
      )}
    </div>
  );
}
