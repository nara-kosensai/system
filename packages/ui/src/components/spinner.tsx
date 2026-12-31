import { Loader2Icon } from 'lucide-react';
import { cn } from '../lib/cn';

/** 読み込み中の回転。label は読み上げの文字（既定は「読み込み中」） */
export function Spinner({
  className,
  label = '読み込み中',
}: {
  className?: string;
  label?: string;
}) {
  return (
    <Loader2Icon
      role="status"
      aria-label={label}
      data-slot="spinner"
      className={cn('size-4 animate-spin text-current', className)}
    />
  );
}
