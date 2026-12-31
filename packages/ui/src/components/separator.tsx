import { Separator as SeparatorPrimitive } from '@base-ui/react/separator';
import { cn } from '../lib/cn';

/** 区切り線。装飾なら decorative（既定）、内容の切れ目を伝えるなら decorative={false} */
export function Separator({
  className,
  orientation = 'horizontal',
  ...props
}: SeparatorPrimitive.Props) {
  return (
    <SeparatorPrimitive
      data-slot="separator"
      orientation={orientation}
      className={cn(
        'shrink-0 bg-border',
        orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px',
        className,
      )}
      {...props}
    />
  );
}
