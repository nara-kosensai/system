import * as React from 'react';
import { cn, focusVisibleRing } from '../lib/cn';

/**
 * 文中のリンク（<a>）。ボタンの見た目の操作には Button を使う（<Button render={<a href="…" />}>）。
 * 外部のサイトへは target="_blank" と rel="noreferrer"、本文の一部として読めるよう下線を付ける。
 */
export function Link({ className, ...props }: React.ComponentProps<'a'>) {
  return (
    <a
      data-slot="link"
      className={cn(
        'rounded-sm font-medium text-text-link underline underline-offset-4 decoration-1 transition-colors hover:decoration-2',
        focusVisibleRing,
        className,
      )}
      {...props}
    />
  );
}
