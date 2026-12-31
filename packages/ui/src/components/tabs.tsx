import { Tabs as TabsPrimitive } from '@base-ui/react/tabs';
import { cn, disabledStyle, focusVisibleRing } from '../lib/cn';

export type TabsProps = Omit<
  TabsPrimitive.Root.Props,
  'value' | 'defaultValue' | 'onValueChange'
> & {
  value?: string | null;
  defaultValue?: string | null;
  onValueChange?: (value: string, eventDetails: TabsPrimitive.Root.ChangeEventDetails) => void;
};

/**
 * タブ。shadcn では TabsTrigger / TabsContent と呼ぶ（Base UI の Tab / Panel に対応）。
 * 矢印キーで移動、Home / End で先頭・末尾。タブの見出しは折り返さない。
 */
export function Tabs({ onValueChange, ...props }: TabsProps) {
  return (
    <TabsPrimitive.Root
      onValueChange={
        onValueChange
          ? (value, eventDetails) => {
              if (typeof value === 'string') {
                onValueChange(value, eventDetails);
              }
            }
          : undefined
      }
      {...props}
    />
  );
}

export function TabsList({ className, ...props }: TabsPrimitive.List.Props) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      className={cn(
        'inline-flex w-fit max-w-full items-center gap-1 overflow-x-auto rounded-lg bg-muted p-1 text-text-2',
        className,
      )}
      {...props}
    />
  );
}

export function TabsTrigger({ className, ...props }: TabsPrimitive.Tab.Props) {
  return (
    <TabsPrimitive.Tab
      data-slot="tabs-trigger"
      className={cn(
        'inline-flex h-10 flex-none items-center justify-center gap-1.5 rounded-md px-3 text-sm font-medium whitespace-nowrap text-text-2 transition-colors sm:h-8',
        'hover:text-foreground data-active:bg-primary data-active:text-primary-foreground',
        '[&_svg]:size-4 [&_svg]:shrink-0',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    />
  );
}

export function TabsContent({ className, ...props }: TabsPrimitive.Panel.Props) {
  return (
    <TabsPrimitive.Panel
      data-slot="tabs-content"
      className={cn('mt-4 outline-none', focusVisibleRing, className)}
      {...props}
    />
  );
}
