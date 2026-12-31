import { useId, useState, type ReactNode } from 'react';
import {
  Checkbox,
  IconButton,
  Label,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from '@kosensai/ui';
import { CircleHelp } from 'lucide-react';
import { roleName, SUBMITTER_ROLES } from '@/lib/documentsAdmin';
import { TEXTS } from '@/lib/texts';

/** 公開後に変えられない設定の理由（欄の横に出す） */
export const LOCKED = TEXTS.adminformFields.lockedAfterPublish;

/** 入力の下に出す文（ARIA の alert で読み上げる） */
export function FieldError({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} role="alert" className={cn('text-destructive text-sm break-words')}>
      {children}
    </p>
  );
}

/**
 * 設定の横に置く「?」。補足をツールチップで出す。
 * ツールチップはホバーとフォーカスでしか開かないので、スマホのために押しても開くようにする。
 */
export function HelpTip({ label, children }: { label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger
        closeOnClick={false}
        onClick={() => setOpen(true)}
        aria-describedby={open ? id : undefined}
        render={
          <IconButton
            aria-label={label}
            variant="ghost"
            className="text-muted-foreground -mt-2.5 -mb-2 size-11 shrink-0 sm:-mt-1 sm:mb-0 sm:size-8"
          />
        }
      >
        <CircleHelp aria-hidden />
      </TooltipTrigger>
      <TooltipContent id={id} role="tooltip" className="space-y-1">
        {children}
      </TooltipContent>
    </Tooltip>
  );
}

export function Check({
  id,
  label,
  checked,
  disabled,
  hint,
  help,
  onChange,
}: {
  id: string;
  label: ReactNode;
  checked: boolean;
  disabled?: boolean;
  hint?: string;
  /** ラベルの横に置く補足（HelpTip）。押してもチェックが動かないよう、ラベルの外に出す */
  help?: ReactNode;
  onChange: (v: boolean) => void;
}) {
  return (
    <div className="flex min-h-9 items-start gap-2">
      <Checkbox
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={(v) => onChange(v === true)}
        className="mt-[3px]"
      />
      <div className="grid gap-0.5">
        <Label htmlFor={id} className="leading-relaxed">
          {label}
        </Label>
        {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      </div>
      {help}
    </div>
  );
}

/** 役割の選択（チェックボックスの並び）。locked なら理由を添えて動かさない */
export function Roles<R extends string>({
  legend,
  idPrefix,
  options,
  labelOf = roleName,
  value,
  disabled,
  locked,
  hint,
  error,
  onToggle,
}: {
  legend: string;
  idPrefix: string;
  options?: readonly R[];
  labelOf?: (role: R) => string;
  value: R[];
  disabled?: boolean;
  locked?: boolean;
  hint?: string;
  error?: string;
  onToggle: (role: R, on: boolean) => void;
}) {
  const list = (options ?? (SUBMITTER_ROLES as unknown as R[])) as R[];
  return (
    <fieldset
      className="space-y-1"
      disabled={disabled}
      aria-describedby={error ? `${idPrefix}-error` : undefined}
    >
      <legend className="text-sm font-medium">
        {legend}
        {locked && <span className="text-muted-foreground ml-2 text-xs font-normal">{LOCKED}</span>}
      </legend>
      <div className="flex flex-wrap gap-x-5">
        {list.map((role) => (
          <Check
            key={role}
            id={`${idPrefix}-${role}`}
            label={labelOf(role)}
            disabled={disabled}
            checked={value.includes(role)}
            onChange={(v) => onToggle(role, v)}
          />
        ))}
      </div>
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      {error && <FieldError id={`${idPrefix}-error`}>{error}</FieldError>}
    </fieldset>
  );
}

export const toggleIn = <T extends string>(
  list: T[],
  v: T,
  on: boolean,
  order: readonly T[],
): T[] => order.filter((o) => (o === v ? on : list.includes(o)));
