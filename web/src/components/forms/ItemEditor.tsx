import { TemplateFile } from '@/components/forms/TemplateFile';
import {
  ITEM_TYPES,
  ITEM_TYPE_LABELS,
  PREFILL_OPTIONS,
  TABLE_MAX_COLUMNS,
  addColumn,
  canPrefill,
  changeType,
  dropColumn,
  hasOptions,
  itemErrors,
  moveToSection,
  newItem,
  placeInSection,
  summaryOptions,
  type EditorSection,
  type FormItem,
  type ItemType,
} from '@/lib/forms/items';
import {
  Button,
  Checkbox,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
} from '@kosensai/ui';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsItemEditor;

/** 値の選択で「入れない」を表す（空の値は選択肢にできないため） */
const NONE = '__none__';
/** 公開後に変えられない項目の理由 */
const LOCKED = T.lockedAfterPublishNote;
/** 審査者だけが書く項目の印（既定の文。団体の追加項目では「委員会が記入」にする） */
const REVIEWER_ONLY = T.reviewerOnlyBadge;

/**
 * フォームの項目の編集（SPEC-11 11-FR-05・74・75）。項目を足し、並べ、項目ごとの設定を直す。
 * sectionId があれば、そのセクションの項目だけを出し、足す・動かすもその中で行う。
 * published のとき、original（公開した版の項目の名前）の種類は変えられない（消して足す）。
 */
export function ItemEditor({
  items,
  onChange,
  showErrors,
  formVersionId,
  sections,
  sectionId,
  published = false,
  original = new Set<string>(),
  emptyText = T.noItems,
  types = ITEM_TYPES,
  prefill = true,
  reviewerLabel = REVIEWER_ONLY,
}: {
  items: FormItem[];
  onChange: (items: FormItem[]) => void;
  showErrors: boolean;
  formVersionId: string;
  sections: EditorSection[];
  /** 出すセクション（省けば全部）。足す項目もこのセクションに入る */
  sectionId?: string;
  published?: boolean;
  /** 公開した版にあった項目の名前（種類を変えない・新しい名前と重ならない） */
  original?: ReadonlySet<string>;
  emptyText?: string;
  /** 使える項目の種類（省けば全部。追加のボタンと種類の選択に出す） */
  types?: readonly ItemType[];
  /** 台帳からの自動入力を出すか（省けば出す） */
  prefill?: boolean;
  /** 審査者だけが書く項目の印の文 */
  reviewerLabel?: string;
}) {
  /** 出す項目（元の並びの位置つき） */
  const visible = items
    .map((item, index) => ({ item, index }))
    .filter(({ item }) => sectionId === undefined || item.section === sectionId);
  const patch = (index: number, next: FormItem) =>
    onChange(items.map((it, i) => (i === index ? next : it)));
  const move = (pos: number, dir: -1 | 1) => {
    const to = pos + dir;
    if (to < 0 || to >= visible.length) return;
    const a = visible[pos]!.index;
    const b = visible[to]!.index;
    const next = [...items];
    [next[a], next[b]] = [next[b]!, next[a]!];
    onChange(next);
  };
  const add = (t: ItemType) => {
    const item = newItem(items, t, {
      section: sectionId ?? sections[sections.length - 1]?.id ?? '',
      published,
      avoid: original,
    });
    onChange(
      sections.length > 0
        ? placeInSection(items, item, sectionId ?? sections[sections.length - 1]!.id, sections)
        : [...items, item],
    );
  };

  return (
    <div className="space-y-4">
      {visible.length === 0 && <p className="text-muted-foreground text-sm">{emptyText}</p>}
      {visible.length > 0 && (
        <ol className="space-y-4">
          {visible.map(({ item, index }, pos) => (
            <li key={item.key} className="min-w-0 space-y-3 rounded-lg border p-3">
              <div className="flex items-center gap-1">
                <span className="text-muted-foreground mr-auto text-sm">
                  {T.itemPosition(pos + 1)}
                </span>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-11"
                  aria-label={T.moveItemUp(pos + 1)}
                  disabled={pos === 0}
                  onClick={() => move(pos, -1)}
                >
                  <ArrowUp aria-hidden />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-11"
                  aria-label={T.moveItemDown(pos + 1)}
                  disabled={pos === visible.length - 1}
                  onClick={() => move(pos, 1)}
                >
                  <ArrowDown aria-hidden />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-11"
                  aria-label={T.deleteItemLabel(pos + 1)}
                  disabled={item.conditional}
                  onClick={() => onChange(items.filter((_, k) => k !== index))}
                >
                  <Trash2 aria-hidden />
                </Button>
              </div>
              {sections.length > 0 && (
                <div className="grid gap-1.5">
                  <Label htmlFor={`item-${index}-section`}>{T.sectionLabel}</Label>
                  <Select
                    value={item.section}
                    onValueChange={(v) => v && onChange(moveToSection(items, index, v, sections))}
                  >
                    <SelectTrigger id={`item-${index}-section`} className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {sections.map((s, n) => (
                        <SelectItem key={s.id} value={s.id}>
                          {s.title.trim() || T.sectionOption(n + 1)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
              {item.conditional ? (
                <p className="text-sm break-words">
                  {item.title}
                  <span className="text-muted-foreground">{T.conditionalItemNote}</span>
                </p>
              ) : (
                <ItemFields
                  item={item}
                  number={pos + 1}
                  onChange={(next) => patch(index, next)}
                  showErrors={showErrors}
                  formVersionId={formVersionId}
                  typeLocked={published && original.has(item.key)}
                  types={types}
                  prefill={prefill}
                  reviewerLabel={reviewerLabel}
                />
              )}
            </li>
          ))}
        </ol>
      )}
      <fieldset>
        <legend className="mb-2 text-sm font-medium">{T.addItem}</legend>
        <div className="flex flex-wrap gap-2">
          {types.map((t) => (
            <Button
              key={t}
              variant="outline"
              size="sm"
              className="h-11 sm:h-9"
              onClick={() => add(t)}
            >
              <Plus aria-hidden />
              {ITEM_TYPE_LABELS[t]}
            </Button>
          ))}
        </div>
      </fieldset>
    </div>
  );
}

function ItemFields({
  item,
  number,
  onChange,
  showErrors,
  formVersionId,
  typeLocked,
  types,
  prefill,
  reviewerLabel,
}: {
  item: FormItem;
  number: number;
  onChange: (item: FormItem) => void;
  showErrors: boolean;
  formVersionId: string;
  typeLocked: boolean;
  types: readonly ItemType[];
  prefill: boolean;
  reviewerLabel: string;
}) {
  const id = `item-${item.key}`;
  const set = <K extends keyof FormItem>(k: K, v: FormItem[K]) => onChange({ ...item, [k]: v });
  const errors = showErrors ? itemErrors(item) : [];
  const summary = summaryOptions(item);
  // 詳しい設定を使っている項目は、開いた形で出す
  const [open] = useState(
    () => item.description !== '' || item.prefill !== '' || item.reviewerOnly,
  );
  return (
    <>
      <div className="grid items-start gap-3 sm:grid-cols-[minmax(0,1fr)_10rem]">
        <div className="grid min-w-0 gap-1.5">
          <Label htmlFor={`${id}-title`}>{T.itemName}</Label>
          <Input
            id={`${id}-title`}
            value={item.title}
            onChange={(e) => set('title', e.target.value)}
            aria-invalid={showErrors && !item.title.trim()}
            aria-describedby={errors.length > 0 ? `${id}-errors` : undefined}
          />
        </div>
        <div className="grid min-w-0 gap-1.5">
          <Label htmlFor={`${id}-type`}>{T.itemKind}</Label>
          {item.type === 'json' ? (
            <p className="text-muted-foreground py-2 text-sm">{T.defineByJson}</p>
          ) : (
            <>
              <Select
                value={item.type}
                disabled={typeLocked}
                onValueChange={(v) => v && onChange(changeType(item, v))}
              >
                <SelectTrigger id={`${id}-type`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {types.map((t) => (
                    <SelectItem key={t} value={t}>
                      {ITEM_TYPE_LABELS[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {typeLocked && <p className="text-muted-foreground text-xs">{LOCKED}</p>}
            </>
          )}
        </div>
      </div>

      {hasOptions(item.type) && (
        <div className="grid gap-1.5">
          <Label htmlFor={`${id}-options`}>{T.optionsOnePerLine}</Label>
          <Textarea
            id={`${id}-options`}
            rows={4}
            value={item.options.join('\n')}
            onChange={(e) => set('options', e.target.value.split('\n'))}
          />
          <Check
            id={`${id}-other`}
            label={T.otherFieldToggle}
            checked={item.other}
            onChange={(v) => set('other', v)}
          />
        </div>
      )}

      {item.type === 'table' && (
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-sm font-medium">{T.columnHeadings}</legend>
          {item.columns.map((c, ci) => (
            <div key={item.columnKeys[ci] ?? ci} className="flex items-center gap-2">
              <Input
                aria-label={T.columnLabel(number, ci + 1)}
                value={c}
                onChange={(e) =>
                  set(
                    'columns',
                    item.columns.map((x, j) => (j === ci ? e.target.value : x)),
                  )
                }
              />
              <Button
                variant="ghost"
                size="icon"
                className="size-11"
                aria-label={T.removeColumnLabel(number, ci + 1)}
                disabled={item.columns.length <= 1}
                onClick={() => onChange(dropColumn(item, ci))}
              >
                <Trash2 aria-hidden />
              </Button>
            </div>
          ))}
          <div>
            <Button
              variant="outline"
              size="sm"
              className="h-11 sm:h-9"
              disabled={item.columns.length >= TABLE_MAX_COLUMNS}
              onClick={() => onChange(addColumn(item, typeLocked))}
            >
              <Plus aria-hidden />
              {T.addColumn}
            </Button>
          </div>
        </fieldset>
      )}

      {summary.length > 0 && (
        <fieldset className="grid gap-1">
          <legend className="text-sm font-medium">{T.summaryColumns}</legend>
          <p className="text-muted-foreground text-xs">{T.summaryColumnsHint}</p>
          <div className="flex flex-wrap gap-x-5">
            {summary.map((o) => (
              <Check
                key={o.key}
                id={`${id}-summary-${o.key}`}
                label={o.label}
                checked={item.summary.includes(o.key)}
                onChange={(v) =>
                  set(
                    'summary',
                    summary
                      .filter((x) => (x.key === o.key ? v : item.summary.includes(x.key)))
                      .map((x) => x.key),
                  )
                }
              />
            ))}
          </div>
        </fieldset>
      )}

      {item.type === 'file' && (
        <TemplateFile
          id={`${id}-template`}
          fileId={item.templateFileId}
          formVersionId={formVersionId}
          onChange={(v) => set('templateFileId', v)}
        />
      )}

      <Check
        id={`${id}-required`}
        label={TEXTS.common.required}
        checked={item.required}
        onChange={(v) => set('required', v)}
      />

      <details open={open}>
        <summary className="text-muted-foreground min-h-11 cursor-pointer py-2.5 text-sm">
          {T.advancedSettings}
        </summary>
        <div className="space-y-3 pt-1">
          <div className="grid gap-1.5">
            <Label htmlFor={`${id}-description`}>{T.description}</Label>
            <Textarea
              id={`${id}-description`}
              rows={2}
              value={item.description}
              onChange={(e) => set('description', e.target.value)}
            />
          </div>
          {prefill && canPrefill(item.type) && (
            <div className="grid gap-1.5">
              <span className="text-sm font-medium">{T.autofill}</span>
              <Select
                value={item.prefill || NONE}
                onValueChange={(v) => v && set('prefill', v === NONE ? '' : v)}
              >
                <SelectTrigger aria-label={T.autofillLabel(number)} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>{TEXTS.common.none}</SelectItem>
                  {PREFILL_OPTIONS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <Check
            id={`${id}-reviewer`}
            label={reviewerLabel}
            checked={item.reviewerOnly}
            onChange={(v) => set('reviewerOnly', v)}
          />
        </div>
      </details>

      {errors.length > 0 && (
        <ul
          id={`${id}-errors`}
          role="alert"
          className="text-destructive list-disc space-y-1 pl-5 text-sm"
        >
          {errors.map((e) => (
            <li key={e}>{e}</li>
          ))}
        </ul>
      )}
    </>
  );
}

function Check({
  id,
  label,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <div className="flex min-h-9 items-center gap-2">
      <Checkbox id={id} checked={checked} onCheckedChange={(v) => onChange(v === true)} />
      <Label htmlFor={id} className="leading-relaxed">
        {label}
      </Label>
    </div>
  );
}
