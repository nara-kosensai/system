import { Tooltip as TooltipPrimitive } from '@base-ui/react/tooltip';
import { cn } from '../lib/cn';

/**
 * ツールチップ。補足の説明に使う。操作の名前は、ツールチップではなく aria-label で持たせる
 * （ツールチップは補足。アイコンだけのボタンには必ず aria-label を付ける）。
 * 触って操作するスマホでは見えないことがあるので、重要な情報は本文に書く。
 */
/** 表示までの待ち時間（ミリ秒）。既存の画面の delayDuration（既定 0）と同じ名前で指定できる */
export function TooltipProvider({
  delayDuration = 0,
  ...props
}: Omit<TooltipPrimitive.Provider.Props, 'delay'> & { delayDuration?: number }) {
  return <TooltipPrimitive.Provider delay={delayDuration} {...props} />;
}
export const Tooltip = TooltipPrimitive.Root;
export const TooltipTrigger = TooltipPrimitive.Trigger;

export function TooltipContent({
  className,
  children,
  sideOffset = 6,
  side = 'top',
  ...props
}: TooltipPrimitive.Popup.Props & {
  sideOffset?: number;
  side?: 'top' | 'right' | 'bottom' | 'left';
}) {
  return (
    <TooltipPrimitive.Portal>
      <TooltipPrimitive.Positioner side={side} sideOffset={sideOffset} className="z-50">
        <TooltipPrimitive.Popup
          data-slot="tooltip-content"
          className={cn(
            'max-w-xs rounded-md bg-primary px-3 py-1.5 text-xs leading-5 text-primary-foreground text-pretty shadow-md',
            'origin-(--transform-origin) transition-[opacity,transform] duration-150',
            'data-starting-style:opacity-0 data-ending-style:opacity-0',
            className,
          )}
          {...props}
        >
          {children}
        </TooltipPrimitive.Popup>
      </TooltipPrimitive.Positioner>
    </TooltipPrimitive.Portal>
  );
}
