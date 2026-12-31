import { Field as FieldPrimitive } from '@base-ui/react/field';
import { Fieldset as FieldsetPrimitive } from '@base-ui/react/fieldset';
import { cn } from '../lib/cn';

/**
 * フォームの 1 項目: 見出し（Label）・補足（Description）・エラー（Error）を、
 * 入力欄（Input / Textarea / Checkbox など）と aria-labelledby / aria-describedby で結ぶ。
 *
 * <Field name="email">
 *   <FieldLabel>メールアドレス</FieldLabel>
 *   <Input type="email" />
 *   <FieldDescription>大学のアドレスを入力</FieldDescription>
 *   <FieldError>メールアドレスの形式が違います</FieldError>
 * </Field>
 *
 * エラーは、置いたときに表示される。出すかどうかは呼び出し側で決める（{error && <FieldError>…}）。
 */
export function Field({ className, ...props }: FieldPrimitive.Root.Props) {
  return (
    <FieldPrimitive.Root
      data-slot="field"
      className={cn('flex w-full flex-col gap-2', className)}
      {...props}
    />
  );
}

export function FieldLabel({ className, ...props }: FieldPrimitive.Label.Props) {
  return (
    <FieldPrimitive.Label
      data-slot="field-label"
      className={cn(
        'flex items-center gap-2 text-sm leading-none font-medium text-foreground select-none',
        className,
      )}
      {...props}
    />
  );
}

export function FieldDescription({ className, ...props }: FieldPrimitive.Description.Props) {
  return (
    <FieldPrimitive.Description
      data-slot="field-description"
      className={cn('text-sm text-text-3', className)}
      {...props}
    />
  );
}

/**
 * エラーの文字。置いたときに表示する（既定の match は true）。
 * 「入力が空」などの Base UI の検証に任せるときは match="valueMissing" のように ValidityState 名を渡す。
 */
export function FieldError({ className, match = true, ...props }: FieldPrimitive.Error.Props) {
  return (
    <FieldPrimitive.Error
      data-slot="field-error"
      match={match}
      className={cn('text-sm text-text-assertive', className)}
      {...props}
    />
  );
}

/** 関連する複数の項目（ラジオ・チェックの群など）をまとめる。見出しは FieldLegend */
export function FieldSet({ className, ...props }: FieldsetPrimitive.Root.Props) {
  return (
    <FieldsetPrimitive.Root
      data-slot="fieldset"
      className={cn('flex w-full flex-col gap-3', className)}
      {...props}
    />
  );
}

export function FieldLegend({ className, ...props }: FieldsetPrimitive.Legend.Props) {
  return (
    <FieldsetPrimitive.Legend
      data-slot="field-legend"
      className={cn('text-sm font-medium text-foreground', className)}
      {...props}
    />
  );
}
