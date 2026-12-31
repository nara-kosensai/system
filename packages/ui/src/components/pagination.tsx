import { ChevronLeftIcon, ChevronRightIcon } from 'lucide-react';
import { cn } from '../lib/cn';
import { IconButton } from './icon-button';

/**
 * 簡単なページ送り（前へ・次へ・「3 / 10 ページ」）。ページ番号の一覧は出さない。
 * page は 1 から始まる。範囲外には進まない。
 */
export function Pagination({
  page,
  pageCount,
  onPageChange,
  className,
  labels = { previous: '前のページ', next: '次のページ' },
}: {
  page: number;
  pageCount: number;
  onPageChange: (page: number) => void;
  className?: string;
  labels?: { previous: string; next: string };
}) {
  const last = Math.max(1, pageCount);
  return (
    <nav
      aria-label="ページ送り"
      data-slot="pagination"
      className={cn('flex items-center justify-center gap-3', className)}
    >
      <IconButton
        variant="outline"
        aria-label={labels.previous}
        disabled={page <= 1}
        onClick={() => onPageChange(page - 1)}
      >
        <ChevronLeftIcon aria-hidden />
      </IconButton>
      <span className="min-w-24 text-center text-sm tabular-nums" aria-live="polite">
        {page} / {last} ページ
      </span>
      <IconButton
        variant="outline"
        aria-label={labels.next}
        disabled={page >= last}
        onClick={() => onPageChange(page + 1)}
      >
        <ChevronRightIcon aria-hidden />
      </IconButton>
    </nav>
  );
}
