import { Checkbox as CheckboxPrimitive } from '@base-ui/react/checkbox';
import { CheckboxGroup as CheckboxGroupPrimitive } from '@base-ui/react/checkbox-group';
import { CheckIcon, MinusIcon } from 'lucide-react';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * チェックボックス。見出しは <Label> か <FieldLabel> で包み、その文字をタップできるようにする（タップ領域）。
 * checked / indeterminate は data 属性で表示する。
 */
export function Checkbox({ className, ...props }: CheckboxPrimitive.Root.Props) {
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      className={cn(
        'peer inline-flex size-4 shrink-0 items-center justify-center rounded-[4px] border border-input bg-background shadow-xs transition-colors',
        'data-checked:border-primary data-checked:bg-primary data-checked:text-primary-foreground',
        'data-indeterminate:border-primary data-indeterminate:bg-primary data-indeterminate:text-primary-foreground',
        'aria-invalid:border-destructive data-invalid:border-destructive',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...props}
    >
      <CheckboxPrimitive.Indicator
        data-slot="checkbox-indicator"
        className="flex items-center justify-center text-current"
        render={(indicatorProps, state) => (
          <span {...indicatorProps}>
            {/* 一部だけ選んだ（indeterminate）ときは線、選んだときはチェック */}
            {state.indeterminate ? (
              <MinusIcon aria-hidden className="size-3.5" />
            ) : (
              <CheckIcon aria-hidden className="size-3.5" />
            )}
          </span>
        )}
      />
    </CheckboxPrimitive.Root>
  );
}

/** 複数のチェックボックスをまとめる（全部を選ぶ・一部を選ぶ、の親子関係を Base UI が管理する） */
export function CheckboxGroup({ className, ...props }: CheckboxGroupPrimitive.Props) {
  return (
    <CheckboxGroupPrimitive
      data-slot="checkbox-group"
      className={cn('flex flex-col gap-3', className)}
      {...props}
    />
  );
}
