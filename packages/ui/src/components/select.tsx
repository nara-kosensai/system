import * as React from 'react';
import { Select as SelectPrimitive } from '@base-ui/react/select';
import { CheckIcon, ChevronDownIcon } from 'lucide-react';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * 選択肢から 1 つ選ぶ（ネイティブの <select> と同じ操作。キーボードの矢印キーと文字の先頭入力に対応）。
 * 使い方は shadcn と同じ: Select > SelectTrigger(aria-label) > SelectValue、SelectContent > SelectItem。
 */
/** 子の SelectItem（文字の子）から、値→表示名の対応を集める。閉じている間も選んだ名前を出すため */
function collectItems(node: React.ReactNode, out: Record<string, React.ReactNode>) {
  React.Children.forEach(node, (child) => {
    if (!React.isValidElement<{ children?: React.ReactNode; value?: unknown }>(child)) return;
    if (child.type === SelectItem && typeof child.props.value === 'string') {
      out[child.props.value] = child.props.children;
    } else if (child.props.children) {
      collectItems(child.props.children, out);
    }
  });
  return out;
}

/** 選択の入れ物。items を省略すると、SelectItem の文字から自動で表示名を作る */
export function Select<Value = string>({
  items,
  children,
  ...props
}: SelectPrimitive.Root.Props<Value>) {
  const derived = React.useMemo(() => items ?? collectItems(children, {}), [items, children]);
  return (
    <SelectPrimitive.Root<Value> items={derived} {...props}>
      {children}
    </SelectPrimitive.Root>
  );
}

export function SelectGroup({ className, ...props }: SelectPrimitive.Group.Props) {
  return <SelectPrimitive.Group data-slot="select-group" className={cn(className)} {...props} />;
}

export function SelectValue({ className, ...props }: SelectPrimitive.Value.Props) {
  return (
    <SelectPrimitive.Value
      data-slot="select-value"
      className={cn('line-clamp-1 flex items-center', className)}
      {...props}
    />
  );
}

export function SelectTrigger({
  className,
  size = 'default',
  children,
  ...props
}: SelectPrimitive.Trigger.Props & { size?: 'sm' | 'default' }) {
  return (
    <SelectPrimitive.Trigger
      data-slot="select-trigger"
      data-size={size}
      className={cn(
        'flex w-fit min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-background px-3 text-base whitespace-nowrap text-foreground shadow-xs transition-colors',
        'h-11 sm:h-9 sm:text-sm data-[size=sm]:h-10 data-[size=sm]:sm:h-8',
        'data-[placeholder]:text-text-3 *:data-[slot=select-value]:line-clamp-1',
        'aria-invalid:border-destructive data-invalid:border-destructive',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    >
      {children}
      <SelectPrimitive.Icon data-slot="select-icon" className="flex text-text-3">
        <ChevronDownIcon aria-hidden className="size-4" />
      </SelectPrimitive.Icon>
    </SelectPrimitive.Trigger>
  );
}

/** 開いた選択肢の一覧。画面の端で位置を調整する（Positioner）。 */
export function SelectContent({
  className,
  children,
  sideOffset = 4,
  ...props
}: SelectPrimitive.Popup.Props & { sideOffset?: number }) {
  return (
    <SelectPrimitive.Portal>
      <SelectPrimitive.Positioner
        sideOffset={sideOffset}
        alignItemWithTrigger={false}
        className="z-50 outline-none"
      >
        <SelectPrimitive.Popup
          data-slot="select-content"
          className={cn(
            'max-h-(--available-height) min-w-(--anchor-width) overflow-y-auto rounded-md border bg-popover p-1 text-popover-foreground shadow-md',
            'origin-(--transform-origin) transition-[opacity,transform] duration-150',
            'data-starting-style:opacity-0 data-starting-style:scale-95 data-ending-style:opacity-0',
            className,
          )}
          {...props}
        >
          {children}
        </SelectPrimitive.Popup>
      </SelectPrimitive.Positioner>
    </SelectPrimitive.Portal>
  );
}

export function SelectLabel({ className, ...props }: SelectPrimitive.GroupLabel.Props) {
  return (
    <SelectPrimitive.GroupLabel
      data-slot="select-label"
      className={cn('px-2 py-1.5 text-xs text-text-3', className)}
      {...props}
    />
  );
}

export function SelectItem({ className, children, ...props }: SelectPrimitive.Item.Props) {
  return (
    <SelectPrimitive.Item
      data-slot="select-item"
      className={cn(
        'relative flex min-h-11 w-full cursor-default items-center gap-2 rounded-sm py-1.5 pr-8 pl-2 text-base outline-none select-none sm:min-h-8 sm:text-sm',
        'data-highlighted:bg-accent data-highlighted:text-accent-foreground',
        'data-disabled:pointer-events-none data-disabled:opacity-50',
        className,
      )}
      {...props}
    >
      <SelectPrimitive.ItemText className="flex-1 truncate">{children}</SelectPrimitive.ItemText>
      <SelectPrimitive.ItemIndicator className="absolute right-2 flex items-center">
        <CheckIcon aria-hidden className="size-4" />
      </SelectPrimitive.ItemIndicator>
    </SelectPrimitive.Item>
  );
}

export function SelectSeparator({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      role="separator"
      data-slot="select-separator"
      className={cn('-mx-1 my-1 h-px bg-border', className)}
      {...props}
    />
  );
}
