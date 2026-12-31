import { Switch as SwitchPrimitive } from '@base-ui/react/switch';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * スイッチ（すぐに反映される ON/OFF）。フォームの送信が必要な選択は Checkbox を使う。
 * 見出しは Label で包む。
 */
export function Switch({ className, ...props }: SwitchPrimitive.Root.Props) {
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      className={cn(
        'inline-flex h-6 w-11 shrink-0 items-center rounded-full border border-transparent bg-input p-0.5 transition-colors sm:h-5 sm:w-9',
        'data-checked:bg-primary',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className={cn(
          'pointer-events-none block size-5 rounded-full bg-background shadow-sm transition-transform sm:size-4',
          'data-checked:translate-x-5 sm:data-checked:translate-x-4',
        )}
      />
    </SwitchPrimitive.Root>
  );
}
