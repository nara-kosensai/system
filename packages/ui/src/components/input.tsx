import { Input as InputPrimitive } from '@base-ui/react/input';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * 1行の入力欄。Field の中に置くと、見出し・説明・エラーと aria で自動的につながる。
 * スマホでは 16px（iOS が入力時に拡大しないため）、PC では 14px。
 */
export function Input({ className, ...props }: InputPrimitive.Props) {
  return (
    <InputPrimitive
      data-slot="input"
      className={cn(
        'h-11 w-full min-w-0 rounded-md border border-input bg-background px-3 py-2 text-base text-foreground shadow-xs',
        'placeholder:text-text-3 file:border-0 file:bg-transparent file:text-sm file:font-medium',
        'transition-colors sm:h-9 sm:text-sm',
        'aria-invalid:border-destructive data-invalid:border-destructive',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    />
  );
}
