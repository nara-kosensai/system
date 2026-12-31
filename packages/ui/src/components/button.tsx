import { Button as ButtonPrimitive } from '@base-ui/react/button';
import { cva, type VariantProps } from 'class-variance-authority';
import * as React from 'react';
import { asChildToRender } from '../lib/asChild';
import { cn, disabledStyle, focusVisibleRing } from '../lib/cn';

export const buttonVariants = cva(
  [
    'inline-flex shrink-0 items-center justify-center gap-2 rounded-full font-medium whitespace-nowrap',
    'cursor-pointer transition-colors select-none [&_svg]:pointer-events-none [&_svg]:shrink-0',
    '[&_svg:not([class*=size-])]:size-4',
    focusVisibleRing,
    disabledStyle,
  ],
  {
    variants: {
      variant: {
        default: 'bg-primary text-primary-foreground hover:bg-primary/90',
        destructive: 'bg-destructive text-destructive-foreground hover:bg-destructive/90',
        outline: 'border border-input bg-background text-foreground hover:bg-accent',
        secondary: 'bg-secondary text-secondary-foreground hover:bg-secondary/80',
        ghost: 'text-foreground hover:bg-accent hover:text-accent-foreground',
        link: 'h-auto p-0 text-text-link underline-offset-4 hover:underline',
        brand: 'bg-brand text-brand-foreground hover:bg-brand/90',
      },
      // 高さは、スマホで 44px 以上（タッチの目安）、PC では 36px
      size: {
        default: 'h-11 px-4 text-sm sm:h-9 has-[>svg]:px-3',
        xs: 'h-7 gap-1 px-2 text-xs [&_svg:not([class*=size-])]:size-3 has-[>svg]:px-1.5',
        sm: 'h-10 gap-1.5 px-3 text-sm sm:h-8 has-[>svg]:px-2.5',
        lg: 'h-12 px-6 text-base sm:h-10 has-[>svg]:px-4',
        icon: 'size-11 sm:size-9',
        'icon-xs': 'size-7 [&_svg:not([class*=size-])]:size-3',
        'icon-sm': 'size-10 sm:size-8',
        'icon-lg': 'size-12 sm:size-10',
      },
    },
    compoundVariants: [
      { variant: 'link', size: ['default', 'sm', 'lg', 'xs'], className: 'h-auto px-0 sm:h-auto' },
    ],
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
);

export type ButtonVariant = NonNullable<VariantProps<typeof buttonVariants>['variant']>;
export type ButtonSize = NonNullable<VariantProps<typeof buttonVariants>['size']>;

export type ButtonProps = ButtonPrimitive.Props &
  VariantProps<typeof buttonVariants> & {
    /**
     * shadcn 互換。子要素（例: <a href>）を描画する要素として使う。
     * 新しいコードでは `render={<a href="…" />}` を使う。
     */
    asChild?: boolean;
  };

/**
 * ボタン。操作（クリック）には <button>、画面の移動には <Button render={<a href="…" />}> か
 * <Button asChild><a href="…">…</a></Button> を使う。
 */
const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { className, variant = 'default', size = 'default', asChild = false, children, render, ...props },
  ref,
) {
  const converted = asChildToRender(asChild, children);
  const element = render ?? converted.render;
  // Base UI は button 以外の要素に role="button" を付けるため、リンク（a や Link）は link に戻す
  const isLink =
    React.isValidElement<{ href?: unknown; to?: unknown }>(element) &&
    (element.type === 'a' || 'href' in element.props || 'to' in element.props);
  return (
    <ButtonPrimitive
      ref={ref}
      data-slot="button"
      data-variant={variant}
      data-size={size}
      render={element}
      nativeButton={React.isValidElement(element) ? element.type === 'button' : undefined}
      role={isLink ? 'link' : undefined}
      className={cn(buttonVariants({ variant, size }), className)}
      {...props}
    >
      {converted.children}
    </ButtonPrimitive>
  );
});

export { Button };
