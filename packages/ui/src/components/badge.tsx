import * as React from 'react';
import { useRender } from '@base-ui/react/use-render';
import { cva, type VariantProps } from 'class-variance-authority';
import { XIcon } from 'lucide-react';
import { cn, focusVisibleRing } from '../lib/cn';
import { asChildToRender } from '../lib/asChild';

export const badgeVariants = cva(
  'inline-flex w-fit shrink-0 items-center justify-center gap-1 rounded-full border border-transparent px-2.5 py-0.5 text-xs leading-5 font-medium whitespace-nowrap [&>svg]:pointer-events-none [&>svg]:size-3',
  {
    variants: {
      variant: {
        default: 'bg-primary text-primary-foreground',
        secondary: 'bg-secondary text-secondary-foreground',
        destructive: 'bg-destructive text-destructive-foreground',
        outline: 'border-border text-foreground',
        ghost: 'text-foreground',
        link: 'text-text-link underline-offset-4 hover:underline',
        brand: 'bg-brand-soft text-brand-soft-foreground',
        success: 'bg-success-soft text-text-success',
        warning: 'bg-warning-soft text-warning-soft-foreground',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

export type BadgeProps = React.ComponentProps<'span'> &
  VariantProps<typeof badgeVariants> & {
    /** shadcn 互換: 子要素（例: <a>）を描画する要素として使う */
    asChild?: boolean;
    /** Base UI 形式: 描画する要素を差し替える */
    render?: React.ReactElement;
  };

/** 状態・件数・カテゴリの小さなラベル。色だけで意味を伝えず、文字でも書く */
export function Badge({
  className,
  variant = 'default',
  asChild = false,
  render,
  children,
  ...props
}: BadgeProps) {
  const converted = asChildToRender(asChild, children);
  return useRender({
    defaultTagName: 'span',
    render: render ?? converted.render,
    props: {
      'data-slot': 'badge',
      'data-variant': variant,
      className: cn(badgeVariants({ variant }), className),
      children: converted.children,
      ...props,
    },
  });
}

export type TagProps = Omit<React.ComponentProps<'span'>, 'children'> & {
  children: React.ReactNode;
  /** 指定すると、末尾に「×」（取り除く）ボタンを出す */
  onRemove?: () => void;
  /** 取り除くボタンの名前（スクリーンリーダー用） */
  removeLabel?: string;
  variant?: BadgeProps['variant'];
};

/** 取り除ける印（フィルタの条件・選んだ人など）。取り除くボタンには名前を付ける */
export function Tag({
  className,
  children,
  onRemove,
  removeLabel = '外す',
  variant = 'secondary',
  ...props
}: TagProps) {
  return (
    <Badge
      variant={variant}
      className={cn('gap-1 py-0.5 pr-1 pl-2.5 text-sm', className)}
      {...props}
    >
      <span>{children}</span>
      {onRemove && (
        <button
          type="button"
          aria-label={removeLabel}
          onClick={onRemove}
          className={cn(
            'inline-flex size-6 items-center justify-center rounded-full hover:bg-black/10 dark:hover:bg-white/15',
            focusVisibleRing,
          )}
        >
          <XIcon aria-hidden className="size-3.5" />
        </button>
      )}
    </Badge>
  );
}
