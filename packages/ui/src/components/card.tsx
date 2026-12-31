import * as React from 'react';
import { useRender } from '@base-ui/react/use-render';
import { cn } from '../lib/cn';

/** 情報のまとまり（枠と面）。中は CardHeader / CardTitle / CardDescription / CardContent / CardFooter */
export function Card({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="card"
      className={cn(
        'flex flex-col gap-4 rounded-xl border bg-card py-5 text-card-foreground shadow-xs sm:gap-6 sm:py-6',
        className,
      )}
      {...props}
    />
  );
}

export function CardHeader({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="card-header"
      className={cn(
        'grid auto-rows-min items-start gap-1.5 px-5 sm:px-6 has-data-[slot=card-action]:grid-cols-[1fr_auto]',
        className,
      )}
      {...props}
    />
  );
}

/** 見出し。既定は div。見出しとして読ませるときは render={<h2 />} を渡す */
export function CardTitle({
  className,
  render,
  children,
  ...props
}: React.ComponentProps<'div'> & { render?: React.ReactElement }) {
  return useRender({
    defaultTagName: 'div',
    render,
    props: {
      'data-slot': 'card-title',
      className: cn('text-lg leading-7 font-semibold text-balance', className),
      children,
      ...props,
    },
  });
}

export function CardDescription({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="card-description"
      className={cn('text-sm leading-6 text-text-3 text-pretty', className)}
      {...props}
    />
  );
}

/** ヘッダーの右上の操作（ボタンなど） */
export function CardAction({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="card-action"
      className={cn('col-start-2 row-span-2 row-start-1 self-start justify-self-end', className)}
      {...props}
    />
  );
}

export function CardContent({ className, ...props }: React.ComponentProps<'div'>) {
  return <div data-slot="card-content" className={cn('px-5 sm:px-6', className)} {...props} />;
}

export function CardFooter({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="card-footer"
      className={cn('flex items-center gap-2 px-5 sm:px-6', className)}
      {...props}
    />
  );
}
