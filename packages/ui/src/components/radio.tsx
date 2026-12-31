import { Radio as RadioPrimitive } from '@base-ui/react/radio';
import { RadioGroup as RadioGroupPrimitive } from '@base-ui/react/radio-group';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/** ラジオボタン。選択肢は RadioGroup の中に置き、value を与える */
export function Radio({ className, ...props }: RadioPrimitive.Root.Props) {
  return (
    <RadioPrimitive.Root
      data-slot="radio"
      className={cn(
        'inline-flex size-4 shrink-0 items-center justify-center rounded-full border border-input bg-background shadow-xs transition-colors',
        'data-checked:border-primary data-checked:bg-primary data-checked:text-primary-foreground',
        'aria-invalid:border-destructive data-invalid:border-destructive',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    >
      <RadioPrimitive.Indicator
        data-slot="radio-indicator"
        className="block size-1.5 rounded-full bg-current"
      />
    </RadioPrimitive.Root>
  );
}

export function RadioGroup({ className, ...props }: RadioGroupPrimitive.Props) {
  return (
    <RadioGroupPrimitive
      data-slot="radio-group"
      className={cn('flex flex-col gap-3', className)}
      {...props}
    />
  );
}
