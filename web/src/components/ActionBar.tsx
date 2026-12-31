import type { ReactNode } from 'react';
import { cn } from '@kosensai/ui';

/**
 * 画面の下に固定する操作バー（保存・提出・公開・選択中の操作など）。
 * スマホでは下部ナビの上に出る（ナビの裏に隠れない）。PC では画面の下端に付く。
 * ページの左右の余白（px-4）いっぱいに広げる。
 */
export function ActionBar({
  children,
  className,
  ...rest
}: { children: ReactNode; className?: string } & Omit<
  React.ComponentProps<'div'>,
  'children' | 'className'
>) {
  return (
    <div
      {...rest}
      className={cn(
        'bg-background/95 sticky z-30 -mx-4 space-y-2 border-t px-4 py-3 backdrop-blur',
        'bottom-[calc(4rem+env(safe-area-inset-bottom))] lg:bottom-0',
        'print:hidden',
        className,
      )}
    >
      {children}
    </div>
  );
}
