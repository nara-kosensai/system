import * as React from 'react';
import { Field as FieldPrimitive } from '@base-ui/react/field';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * 複数行の入力欄（<textarea>）。Base UI に Textarea は無いため、Field.Control を textarea として描画する。
 * Field の中に置くと、見出し・説明・エラーと自動でつながる。
 */
export function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  return (
    <FieldPrimitive.Control
      render={<textarea />}
      data-slot="textarea"
      className={cn(
        'field-sizing-content min-h-20 w-full min-w-0 rounded-md border border-input bg-background px-3 py-2 text-base text-foreground shadow-xs',
        'placeholder:text-text-3 transition-colors sm:text-sm',
        'aria-invalid:border-destructive data-invalid:border-destructive',
        focusVisibleRing,
        disabledStyle,
        className,
      )}
      {...(props as FieldPrimitive.Control.Props)}
    />
  );
}
