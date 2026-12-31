import * as React from 'react';
import { cn } from '../lib/cn';

/** 読み込み中の仮の枠（中身の形をあらかじめ見せる）。読み上げには出さない */
export function Skeleton({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="skeleton"
      aria-hidden
      className={cn('animate-pulse rounded-md bg-muted', className)}
      {...props}
    />
  );
}
