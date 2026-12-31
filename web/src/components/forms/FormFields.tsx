import { TEXTS } from '@/lib/texts';
import { ChevronRight, MessageSquare, Plus } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import {
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldLabel,
  FieldLegend,
  FieldSet,
  Input,
  Radio,
  RadioGroup,
  StatusBadge,
  Textarea,
  cn,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { hasValue } from '@/lib/forms/sections';
import { mdhm } from '@/lib/datetime';
import {
  OTHER_VALUE,
  asNode,
  fieldsOf,
  getIn,
  hasOther,
  itemUiOf,
  newRowOf,
  otherKeyOf,
  pointerOf,
  rawOptionsOf,
  summaryKeysOf,
  type FieldSpec,
  type Node,
} from '@/lib/forms/schema';
import { FileField } from './FileField';
import { AttributedText } from './AttributedText';
import { REVEAL_EVENT, pointerAttr, useForm } from './FormContext';

const T = TEXTS.formsFormFields;

/** 422 などサーバーの検査の文（Base UI の検証とは別なので、FieldError は使わない） */
function ErrorText({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="text-text-assertive text-sm break-words">
      {children}
    </p>
  );
}

/** 様式の項目の一覧（値から効いている項目だけ。並びは ui:order のまま） */
export function FormFields({ fields }: { fields: FieldSpec[] }) {
  return (
    <div className="space-y-6">
      {fields.map((f) => (
        <FieldView key={f.pointer} spec={f} />
      ))}
    </div>
  );
}

/** 一つの項目だけを出す（指摘のすぐ下に入力を置くとき。FormContext の中で使う） */
export function FieldAt({ spec }: { spec: FieldSpec }) {
  return <FieldView spec={spec} />;
}

/** 1項目。見出し・説明・コメントの印・入力（または読み取り）・エラー */
function FieldView({ spec }: { spec: FieldSpec }) {
  const ctx = useForm();
  const value = getIn(ctx.data, spec.path);
  // 審査者だけの項目は、審査者が書けるときだけ入力できる（団体の画面では常に読み取り）
  const readOnly = spec.reviewerOnly ? !ctx.reviewerEditable : !ctx.editable;
  const error = ctx.errors[spec.pointer];

  const comment = ctx.onComment && (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="-my-3 size-11 shrink-0"
      aria-label={T.commentFor(spec.title)}
      onClick={() => ctx.onComment?.(spec.pointer, spec.title)}
    >
      <MessageSquare aria-hidden />
    </Button>
  );

  if (spec.kind === 'object') {
    return (
      <FieldSet
        className={cn('w-full min-w-0 gap-4 rounded-lg border p-3')}
        {...pointerAttr(spec.pointer)}
      >
        <div className="flex items-start justify-between gap-2">
          <FieldLegend className="text-base font-bold">{spec.title}</FieldLegend>
          {comment}
        </div>
        {spec.description && <FieldDescription>{spec.description}</FieldDescription>}
        <FormFields fields={fieldsOf(spec.node, spec.ui, value, spec.path)} />
        {error && <ErrorText>{error}</ErrorText>}
        <RemarkNotes pointer={spec.pointer} />
      </FieldSet>
    );
  }

  return (
    <Field
      name={spec.pointer}
      invalid={!!error}
      className={cn(
        'min-w-0',
        ctx.compact &&
          'sm:grid sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)] sm:items-start sm:gap-x-4',
      )}
      {...pointerAttr(spec.pointer)}
    >
      <div className="flex items-start justify-between gap-2">
        <FieldLabel className="min-w-0 break-words">
          {spec.title}
          {spec.required && !readOnly && (
            <span className="text-destructive ml-1 text-xs">{TEXTS.common.required}</span>
          )}
          {spec.reviewerOnly && (
            <span className="text-muted-foreground ml-1 text-xs">{T.reviewerFillLabel}</span>
          )}
          {ctx.changed?.has(spec.pointer) && (
            <span className="ml-1 rounded bg-sky-100 px-1.5 text-xs text-sky-900 dark:bg-sky-950/60 dark:text-sky-200">
              {T.changedMark}
            </span>
          )}
        </FieldLabel>
        {comment}
      </div>
      <div className="min-w-0 space-y-2">
        {(spec.description || spec.help) && (
          <FieldDescription>{spec.description ?? spec.help}</FieldDescription>
        )}
        <FieldBody spec={spec} value={value} readOnly={readOnly} />
        {error && <ErrorText>{error}</ErrorText>}
        <RemarkNotes pointer={spec.pointer} />
      </div>
    </Field>
  );
}

/** 項目の下に出す未解決の指摘（審査の画面で、指摘を項目のすぐ下に見せる） */
function RemarkNotes({ pointer }: { pointer: string }) {
  const ctx = useForm();
  const list = ctx.remarks?.[pointer] ?? [];
  const draft = ctx.inlineDraft?.(pointer) ?? null;
  if (list.length === 0 && draft === null) return null;
  return (
    <>
      {list.length > 0 && (
        <ul className="space-y-2">
          {list.map((c) => (
            <li
              key={c.id}
              className="border-l-4 border-amber-600 bg-amber-50 px-3 py-2 text-sm dark:bg-amber-950/40"
            >
              <p className="text-amber-900 font-bold dark:text-amber-200">{T.remarkLabel}</p>
              <p className="break-words whitespace-pre-wrap">
                <AttributedText segments={c.segments ?? []} text={c.body} />
              </p>
            </li>
          ))}
        </ul>
      )}
      {draft}
    </>
  );
}

type BodyProps = { spec: FieldSpec; value: unknown; readOnly: boolean };

/** 種類ごとの入力（または読み取り） */
function FieldBody({ spec, value, readOnly }: BodyProps) {
  if (spec.kind === 'table') return <TableField spec={spec} value={value} readOnly={readOnly} />;
  if (spec.kind === 'file') return <FileField spec={spec} value={value} readOnly={readOnly} />;
  if (spec.kind === 'unknown')
    return (
      <pre className="bg-muted max-w-full overflow-x-auto rounded-md p-2 text-sm break-all whitespace-pre-wrap">
        {JSON.stringify(value ?? null, null, 2)}
      </pre>
    );
  return readOnly ? (
    <ReadValue spec={spec} value={value} />
  ) : (
    <ScalarInput spec={spec} value={value} />
  );
}

const emptyToUndef = (s: string) => (s === '' ? undefined : s);

/** datetime-local（ローカルの時刻）と ISO（date-time）の変換 */
const isoToLocal = (v: unknown): string => {
  if (typeof v !== 'string') return '';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

/** 入力の部品（値は本物の型に戻して入れる） */
function ScalarInput({ spec, value }: { spec: FieldSpec; value: unknown }) {
  const ctx = useForm();
  const set = (v: unknown) => ctx.setAt(spec.path, v);
  const str = typeof value === 'string' ? value : '';
  const placeholder = spec.placeholder;

  switch (spec.kind) {
    case 'text':
      return (
        <Input
          value={str}
          placeholder={placeholder}
          autoComplete="off"
          onChange={(e) => set(emptyToUndef(e.target.value))}
          className="h-11 text-base sm:h-9 sm:text-sm"
        />
      );
    case 'longtext':
      return (
        <Textarea
          value={str}
          rows={4}
          placeholder={placeholder}
          onChange={(e) => set(emptyToUndef(e.target.value))}
          className="text-base sm:text-sm"
        />
      );
    case 'number': {
      const isInt = asNode(spec.node).type === 'integer';
      return (
        <Input
          type="number"
          inputMode={isInt ? 'numeric' : 'decimal'}
          step={isInt ? 1 : 'any'}
          value={typeof value === 'number' ? String(value) : ''}
          placeholder={placeholder}
          onChange={(e) => {
            const raw = e.target.value;
            if (raw === '') return set(undefined);
            const n = Number(raw);
            if (Number.isFinite(n) && (!isInt || Number.isInteger(n))) set(n);
          }}
          className="h-11 w-40 text-base sm:h-9 sm:text-sm"
        />
      );
    }
    case 'rating':
      return <RatingInput spec={spec} value={value} />;
    case 'date':
    case 'time':
      return (
        <Input
          type={spec.kind}
          value={str}
          onChange={(e) => set(emptyToUndef(e.target.value))}
          className="h-11 w-auto text-base sm:h-9 sm:text-sm"
        />
      );
    case 'datetime':
      return (
        <Input
          type="datetime-local"
          value={isoToLocal(value)}
          onChange={(e) => {
            const raw = e.target.value;
            if (raw === '') return set(undefined);
            const d = new Date(raw);
            if (!Number.isNaN(d.getTime())) set(d.toISOString());
          }}
          className="h-11 w-auto text-base sm:h-9 sm:text-sm"
        />
      );
    case 'boolean':
      return (
        <label className="flex min-h-11 items-center gap-3">
          <Checkbox checked={value === true} onCheckedChange={(c) => set(c === true)} />
          <span className="text-sm">{spec.title}</span>
        </label>
      );
    case 'choice':
      return <ChoiceInput spec={spec} value={value} />;
    case 'multi':
      return <MultiInput spec={spec} value={value} />;
    case 'object':
      return null;
    default:
      return null;
  }
}

/** 選んだ値を、様式の型（数値・文字列）に戻す */
function castOption(spec: FieldSpec, s: string): unknown {
  const raw = rawOptionsOf(spec.node).find((x) => String(x) === s);
  return raw ?? s;
}

/** 「その他」の自由記述の項目（兄弟の鍵）。その他が選ばれているときだけ出す */
function OtherText({ spec, selected }: { spec: FieldSpec; selected: boolean }) {
  const ctx = useForm();
  if (!spec.other || !selected) return null;
  const path = [...spec.path.slice(0, -1), otherKeyOf(spec.key)];
  const v = getIn(ctx.data, path);
  return (
    <Input
      aria-label={T.otherTextFor(spec.title)}
      placeholder={T.otherTextPlaceholder}
      value={typeof v === 'string' ? v : ''}
      onChange={(e) => ctx.setAt(path, emptyToUndef(e.target.value))}
      className="h-11 text-base sm:h-9 sm:text-sm"
    />
  );
}

function ChoiceInput({ spec, value }: { spec: FieldSpec; value: unknown }) {
  const ctx = useForm();
  const current = typeof value === 'string' || typeof value === 'number' ? String(value) : '';
  return (
    <div className="space-y-2">
      <RadioGroup
        aria-label={spec.title}
        value={current}
        onValueChange={(v) => ctx.setAt(spec.path, castOption(spec, String(v)))}
        className="gap-1"
      >
        {spec.options.map((o) => (
          <label key={o.value} className="flex min-h-11 items-center gap-3 rounded-md px-1">
            <Radio value={o.value} />
            <span className="text-sm break-words">{o.label}</span>
          </label>
        ))}
      </RadioGroup>
      <OtherText spec={spec} selected={current === OTHER_VALUE} />
    </div>
  );
}

function MultiInput({ spec, value }: { spec: FieldSpec; value: unknown }) {
  const ctx = useForm();
  const list = Array.isArray(value) ? value.map(String) : [];
  const toggle = (o: string, on: boolean) => {
    const next = on ? [...list, o] : list.filter((x) => x !== o);
    ctx.setAt(spec.path, next.length === 0 ? undefined : next.map((x) => castOption(spec, x)));
  };
  return (
    <div className="space-y-2">
      <div className="space-y-1">
        {spec.options.map((o) => (
          <label key={o.value} className="flex min-h-11 items-center gap-3 px-1">
            <Checkbox
              checked={list.includes(o.value)}
              onCheckedChange={(c) => toggle(o.value, c === true)}
            />
            <span className="text-sm break-words">{o.label}</span>
          </label>
        ))}
      </div>
      <OtherText spec={spec} selected={hasOther(list)} />
    </div>
  );
}

/** 段階評価（1〜5 など）。同じ数をもう一度押すと外す */
function RatingInput({ spec, value }: { spec: FieldSpec; value: unknown }) {
  const ctx = useForm();
  const nums = Array.from({ length: spec.max - spec.min + 1 }, (_, i) => spec.min + i);
  return (
    <div role="group" aria-label={spec.title} className="flex flex-wrap gap-2">
      {nums.map((n) => {
        const on = value === n;
        return (
          <Button
            key={n}
            type="button"
            variant={on ? 'default' : 'outline'}
            aria-pressed={on}
            className="size-11 tabular-nums"
            onClick={() => ctx.setAt(spec.path, on ? undefined : n)}
          >
            {n}
          </Button>
        );
      })}
    </div>
  );
}

/** 表（object の配列）。スマホではカード、広い幅では2列に並ぶ。行の id は追加のときに作る */
/** 行に値があるか（id だけの行は空） */
const rowHasValue = (row: Record<string, unknown>) =>
  Object.entries(row).some(([k, v]) => k !== 'id' && hasValue(v));

/** 1項目の表示の文字（要約・印刷に使う）。空は 未入力、添付は 添付あり */
function textOf(spec: FieldSpec, value: unknown): string {
  if (!hasValue(value)) return TEXTS.formFields.empty;
  if (typeof value === 'boolean') return value ? T.yes : T.no;
  if (spec.kind === 'file') return T.hasAttachment;
  if (spec.kind === 'table' && Array.isArray(value)) return T.rowCount(value.length);
  if (typeof value === 'number' || typeof value === 'string') {
    const s = String(value);
    if (spec.kind === 'choice') return optionLabel(spec, s);
    if (spec.kind === 'rating') return `${s} / ${spec.max}`;
    if (spec.kind === 'datetime') return mdhm(s);
    return s;
  }
  if (Array.isArray(value))
    return value.map((v) => optionLabel(spec, String(v as string))).join('、');
  return T.hasInput;
}

/** 項目の JSON Pointer が、行（のポインタ）の中にあるか */
const under = (pointer: string, rowPointer: string) =>
  pointer === rowPointer || pointer.startsWith(`${rowPointer}/`);

/** 表の行。要約の一覧（1行1枚）と、押すと開く詳細（Dialog）。行は id で追い、ほかの人の変更で入れ替わらない */
function TableField({
  spec,
  value,
  readOnly,
}: {
  spec: FieldSpec;
  value: unknown;
  readOnly: boolean;
}) {
  const ctx = useForm();
  const confirm = useConfirm();
  const rows = (Array.isArray(value) ? value : []) as Record<string, unknown>[];
  const itemNode: Node = asNode(spec.node.items);
  const itemUi = itemUiOf(spec.ui);
  const summaryKeys = summaryKeysOf(spec.node, spec.ui);
  const rowPointer = (i: number) => pointerOf([...spec.path, i]);
  const keyOf = (row: Record<string, unknown>, i: number) =>
    typeof row.id === 'string' ? `id:${row.id}` : `i:${i}`;

  const [openKey, setOpenKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const openIndex = openKey === null ? -1 : rows.findIndex((r, i) => keyOf(r, i) === openKey);

  // 開いている行が消えた（ほかの人の変更など）なら閉じて知らせる
  useEffect(() => {
    if (openKey !== null && openIndex === -1) {
      setOpenKey(null);
      setNotice(TEXTS.formFields.openRowRemoved);
    }
  }, [openKey, openIndex]);

  // 項目へ移る要求（422・コメント）は、その行を開く
  useEffect(() => {
    const onReveal = (e: Event) => {
      const p = (e as CustomEvent<string>).detail;
      const hit = rows.findIndex((_, i) => under(p, rowPointer(i)));
      if (hit >= 0) setOpenKey(keyOf(rows[hit]!, hit));
    };
    window.addEventListener(REVEAL_EVENT, onReveal);
    return () => window.removeEventListener(REVEAL_EVENT, onReveal);
  });

  const setRows = (next: Record<string, unknown>[]) => ctx.setAt(spec.path, next);

  const add = () => {
    const row = newRowOf(itemNode);
    setNotice('');
    setRows([...rows, row]);
    setOpenKey(keyOf(row, rows.length));
  };

  const removeAt = async (i: number) => {
    const row = rows[i];
    if (!row) return;
    if (rowHasValue(row)) {
      const ok = await confirm({
        title: T.confirmRemoveRow(spec.title, i + 1),
        description: TEXTS.formFields.rowInputLost,
        confirmLabel: TEXTS.common.erase,
        destructive: true,
      });
      if (!ok) return;
    }
    setOpenKey(null);
    setRows(rows.filter((_, j) => j !== i));
  };

  // 完了: まったく空の行（id だけ）は残さない
  const done = () => {
    if (!readOnly && openIndex >= 0 && !rowHasValue(rows[openIndex]!)) {
      setRows(rows.filter((_, j) => j !== openIndex));
    }
    setOpenKey(null);
  };

  const open = openIndex >= 0 ? rows[openIndex] : undefined;
  const openFields = open ? fieldsOf(itemNode, itemUi, open, [...spec.path, openIndex]) : [];

  return (
    <div className="space-y-3">
      {notice && (
        <p role="status" className="text-muted-foreground text-sm">
          {notice}
        </p>
      )}
      {rows.length === 0 && <p className="text-muted-foreground text-sm">{T.noRows}</p>}
      <ul className="space-y-3 print:hidden">
        {rows.map((row, i) => {
          const rp = rowPointer(i);
          const fields = fieldsOf(itemNode, itemUi, row, [...spec.path, i]);
          const failed = Object.keys(ctx.errors).some((p) => under(p, rp));
          const commented = [...ctx.marked].some((p) => under(p, rp));
          const missing =
            !readOnly &&
            fields.some((f) => f.required && !f.reviewerOnly && !hasValue(getIn(ctx.data, f.path)));
          const shown = summaryKeys
            .map((k) => fields.find((f) => f.key === k))
            .filter((f): f is FieldSpec => f !== undefined);
          return (
            <li
              key={keyOf(row, i)}
              className={cn(
                'bg-card min-w-0 rounded-lg border',
                failed && 'border-destructive ring-destructive/40 ring-1',
              )}
            >
              <Button
                type="button"
                variant="ghost"
                className="h-auto min-h-11 w-full justify-start gap-3 rounded-lg sm:h-auto px-3 py-3 whitespace-normal text-left"
                onClick={() => setOpenKey(keyOf(row, i))}
              >
                <span className="min-w-0 flex-1 space-y-1">
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium">
                      {spec.title} {i + 1}
                    </span>
                    {failed && <StatusBadge tone="danger">{TEXTS.formFields.needsFix}</StatusBadge>}
                    {missing && (
                      <StatusBadge tone="pending">{TEXTS.formFields.hasUnfilled}</StatusBadge>
                    )}
                    {commented && (
                      <StatusBadge tone="attention">
                        {ctx.markLabel ?? TEXTS.formFields.hasComments}
                      </StatusBadge>
                    )}
                  </span>
                  <span className="block space-y-0.5">
                    {shown.map((f) => (
                      <span
                        key={f.key}
                        className="text-muted-foreground line-clamp-2 block text-sm break-words"
                      >
                        {f.title}: {textOf(f, getIn(ctx.data, f.path))}
                      </span>
                    ))}
                  </span>
                </span>
                <ChevronRight aria-hidden className="text-muted-foreground size-4 shrink-0" />
              </Button>
            </li>
          );
        })}
      </ul>
      {/* 印刷は、閉じている行も含めて全部の値を出す（画面の一覧は印刷で隠す） */}
      <div className="hidden space-y-3 print:block">
        {rows.map((row, i) => (
          <div key={keyOf(row, i)} className="space-y-1 border-b pb-2">
            <p className="text-sm font-medium">
              {spec.title} {i + 1}
            </p>
            <PrintFields fields={fieldsOf(itemNode, itemUi, row, [...spec.path, i])} />
          </div>
        ))}
      </div>
      {!readOnly && (
        <Button type="button" variant="outline" className="h-11 w-full sm:w-auto" onClick={add}>
          <Plus aria-hidden />
          {TEXTS.formFields.addRow(spec.title)}
        </Button>
      )}
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && done()}>
        <DialogContent className="max-sm:top-0 max-sm:left-0 max-sm:h-dvh max-sm:max-h-none max-sm:w-full max-sm:max-w-none max-sm:translate-x-0 max-sm:translate-y-0 max-sm:rounded-none sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {spec.title} {openIndex + 1}
            </DialogTitle>
            {readOnly && <DialogDescription>{T.readOnlyNotice}</DialogDescription>}
          </DialogHeader>
          <FormFields fields={openFields} />
          <DialogFooter className="flex-wrap gap-2 sm:justify-between">
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                className="h-11 sm:h-8"
                disabled={openIndex <= 0}
                onClick={() => setOpenKey(keyOf(rows[openIndex - 1]!, openIndex - 1))}
              >
                {TEXTS.formFields.previousRow}
              </Button>
              <Button
                type="button"
                variant="outline"
                className="h-11 sm:h-8"
                disabled={openIndex < 0 || openIndex >= rows.length - 1}
                onClick={() => setOpenKey(keyOf(rows[openIndex + 1]!, openIndex + 1))}
              >
                {TEXTS.formFields.nextRow}
              </Button>
            </div>
            <div className="flex gap-2">
              {!readOnly && (
                <Button
                  type="button"
                  variant="ghost"
                  className="h-11 sm:h-8"
                  onClick={() => void removeAt(openIndex)}
                >
                  {TEXTS.formFields.removeRow}
                </Button>
              )}
              <Button type="button" className="h-11 sm:h-8" onClick={done}>
                {TEXTS.formFields.done}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

/**
 * 印刷の項目の並び（表は行ごとに、入れ子も含めて全部の値を出す）。読み取り専用の一覧としても使う（FormContext の data を読む）
 */
export function PrintFields({ fields }: { fields: FieldSpec[] }) {
  const ctx = useForm();
  return (
    <dl className="grid gap-x-3 gap-y-1 text-sm">
      {fields.map((f) => {
        const value = getIn(ctx.data, f.path);
        if (f.kind === 'table' && Array.isArray(value)) {
          return (
            <div key={f.pointer} className="col-span-full space-y-1">
              <dt className="font-medium">{f.title}</dt>
              {value.map((row, i) => (
                <div key={i} className="ml-3 border-l pl-2">
                  <PrintFields
                    fields={fieldsOf(asNode(f.node.items), itemUiOf(f.ui), row, [...f.path, i])}
                  />
                </div>
              ))}
            </div>
          );
        }
        if (f.kind === 'object') {
          return (
            <div key={f.pointer} className="col-span-full">
              <dt className="font-medium">{f.title}</dt>
              <PrintFields fields={fieldsOf(f.node, f.ui, value, f.path)} />
            </div>
          );
        }
        return (
          <div key={f.pointer} className="grid grid-cols-[minmax(0,10rem)_1fr] gap-2">
            <dt className="text-muted-foreground break-words">{f.title}</dt>
            <dd className="break-words whitespace-pre-wrap">{textOf(f, value)}</dd>
          </div>
        );
      })}
    </dl>
  );
}

/** 読み取り専用の表示（値は文字列としてそのまま出す） */
function ReadValue({ spec, value }: { spec: FieldSpec; value: unknown }) {
  const none = <span className="text-muted-foreground text-sm">{TEXTS.formFields.empty}</span>;
  if (value === undefined || value === null || value === '') return none;
  let text: ReactNode;
  if (typeof value === 'boolean') text = value ? T.yes : T.no;
  else if (typeof value === 'number' || typeof value === 'string') {
    const s = String(value);
    if (spec.kind === 'choice') text = optionLabel(spec, s);
    else if (spec.kind === 'rating') text = `${s} / ${spec.max}`;
    else if (spec.kind === 'datetime') text = mdhm(s);
    else text = s;
  } else if (Array.isArray(value))
    text = value.map((v) => optionLabel(spec, String(v as string))).join('、');
  else text = JSON.stringify(value);
  return <p className="text-sm break-words whitespace-pre-wrap">{text}</p>;
}

function optionLabel(spec: FieldSpec, v: string): string {
  return spec.options.find((o) => o.value === v)?.label ?? v;
}
