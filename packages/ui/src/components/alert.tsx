import { cva, type VariantProps } from 'class-variance-authority';
import * as React from 'react';
import { cn } from '../lib/cn';

export const alertVariants = cva(
  'relative grid w-full grid-cols-[0_1fr] items-start gap-y-1 rounded-lg border px-4 py-3 text-sm leading-6 has-[>svg]:grid-cols-[calc(var(--spacing)*4)_1fr] has-[>svg]:gap-x-3 [&>svg]:size-4 [&>svg]:translate-y-1 [&>svg]:text-current',
  {
    variants: {
      variant: {
        default: 'bg-card text-card-foreground',
        destructive: 'border-assertive-soft bg-assertive-soft text-text-assertive',
        info: 'border-info-soft bg-info-soft text-info-soft-foreground',
        warning: 'border-warning-soft bg-warning-soft text-warning-soft-foreground',
        success: 'border-success-soft bg-success-soft text-text-success',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

/**
 * 注意・結果の知らせ（画面の中に置く）。既定の role は alert（読み上げられる）。
 * 目立たせる必要のない補足は role="status" を指定する。
 */
export function Alert({
  className,
  variant,
  role = 'alert',
  ...props
}: React.ComponentProps<'div'> & VariantProps<typeof alertVariants>) {
  return (
    <div
      data-slot="alert"
      role={role}
      className={cn(alertVariants({ variant }), className)}
      {...props}
    />
  );
}

export function AlertTitle({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="alert-title"
      className={cn('col-start-2 font-medium tracking-tight', className)}
      {...props}
    />
  );
}

export function AlertDescription({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="alert-description"
      className={cn(
        'col-start-2 grid justify-items-start gap-1 text-current/85 [&_p]:leading-6',
        className,
      )}
      {...props}
    />
  );
}
