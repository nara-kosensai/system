import { TEXTS } from '@/lib/texts';
import type { Ref } from 'react';
import {
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Textarea,
} from '@kosensai/ui';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { FormPreview } from '@/components/forms/FormPreview';
import { ItemEditor } from '@/components/forms/ItemEditor';
import { ItemOrder } from '@/components/forms/ItemOrder';
import { Notice, Section } from '@/components/Page';
import {
  deleteSection,
  moveSection,
  newSectionId,
  type EditorSection,
  type FormItem,
} from '@/lib/forms/items';
import { FieldError } from './fields';
import { JsonEditor } from './JsonEditor';
import { sectionTitleError, emptySectionIds, type Definition } from './model';

const T = TEXTS.adminformStepItems;

/**
 * ③ 項目（セクションごとの項目・JSON）。編集・並べ替え・回答者の画面のプレビューを、タブで分けて出す
 * （並べると、編集とプレビューを見間違えるため）。
 */
export function StepItems({
  headingRef,
  name,
  custom,
  published,
  items,
  sections,
  onItems,
  onSections,
  showErrors,
  publishTried,
  def,
  onDef,
  onValid,
  formVersionId,
  confirming,
  preview,
  onPreview,
  original,
  source,
}: {
  headingRef: Ref<HTMLHeadingElement>;
  name: string;
  /** 専用画面の型（項目は JSON で直す） */
  custom: boolean;
  published: boolean;
  items: FormItem[];
  sections: EditorSection[];
  onItems: (items: FormItem[]) => void;
  onSections: (sections: EditorSection[]) => void;
  showErrors: boolean;
  /** 公開を押した（空のセクションを出す） */
  publishTried: boolean;
  def: Definition;
  onDef: (d: Definition) => void;
  onValid: (ok: boolean) => void;
  formVersionId: string;
  confirming: boolean;
  preview: Record<string, unknown>;
  onPreview: (next: Record<string, unknown>) => void;
  /** 公開した版の項目の名前 */
  original: ReadonlySet<string>;
  /** 元にするフォームの選択（新しいフォームだけ） */
  source?: {
    value: string;
    options: { value: string; label: string }[];
    pending: boolean;
    onPick: (v: string) => void;
  };
}) {
  const empty = new Set(publishTried ? emptySectionIds(items, sections) : []);
  const addSection = () => {
    if (sections.length === 0) {
      // 今の項目を「セクション1」に入れ、「セクション2」を足す
      const first: EditorSection = {
        id: newSectionId([]),
        title: T.firstSectionName,
        description: '',
      };
      const second: EditorSection = {
        id: newSectionId([first]),
        title: T.secondSectionName,
        description: '',
      };
      onSections([first, second]);
      onItems(items.map((i) => ({ ...i, section: first.id })));
      return;
    }
    const next: EditorSection = {
      id: newSectionId(sections),
      title: T.nextSectionName(sections.length + 1),
      description: '',
    };
    onSections([...sections, next]);
  };
  const patchSection = (id: string, patch: Partial<EditorSection>) =>
    onSections(sections.map((s) => (s.id === id ? { ...s, ...patch } : s)));
  const remove = (id: string) => {
    const r = deleteSection(items, sections, id);
    onItems(r.items);
    onSections(r.sections);
  };
  const move = (id: string, dir: -1 | 1) => {
    const r = moveSection(items, sections, id, dir);
    onItems(r.items);
    onSections(r.sections);
  };

  const editor = (
    <div className="space-y-6">
      {source && source.options.length > 0 && (
        <div className="grid gap-1.5">
          <Label htmlFor="fm-source">{T.sourceForm}</Label>
          <Select
            value={source.value}
            onValueChange={(v) => v && v !== source.value && source.onPick(v)}
            disabled={source.pending}
          >
            <SelectTrigger id="fm-source" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {source.options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      {custom && <Notice>{T.customScreenNotice}</Notice>}
      {!custom && sections.length === 0 && (
        <ItemEditor
          items={items}
          onChange={onItems}
          showErrors={showErrors}
          formVersionId={formVersionId}
          sections={sections}
          published={published}
          original={original}
        />
      )}
      {!custom &&
        sections.map((s, i) => {
          const title = sectionTitleError(s);
          return (
            <div key={s.id} className="bg-muted/30 space-y-4 rounded-xl border p-3">
              <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
                <div className="grid min-w-0 gap-1.5">
                  <Label htmlFor={`sec-${s.id}-title`}>{T.sectionNameLabel(i + 1)}</Label>
                  <Input
                    id={`sec-${s.id}-title`}
                    value={s.title}
                    maxLength={100}
                    onChange={(e) => patchSection(s.id, { title: e.target.value })}
                    aria-invalid={showErrors && !!title}
                    aria-describedby={showErrors && title ? `sec-${s.id}-error` : undefined}
                  />
                </div>
                <div className="flex items-end gap-1">
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11"
                    aria-label={T.sectionMoveUp(i + 1)}
                    disabled={i === 0}
                    onClick={() => move(s.id, -1)}
                  >
                    <ArrowUp aria-hidden />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11"
                    aria-label={T.sectionMoveDown(i + 1)}
                    disabled={i === sections.length - 1}
                    onClick={() => move(s.id, 1)}
                  >
                    <ArrowDown aria-hidden />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11"
                    aria-label={T.sectionRemove(i + 1)}
                    onClick={() => remove(s.id)}
                  >
                    <Trash2 aria-hidden />
                  </Button>
                </div>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor={`sec-${s.id}-desc`}>{T.sectionDescription}</Label>
                <Textarea
                  id={`sec-${s.id}-desc`}
                  rows={2}
                  value={s.description}
                  onChange={(e) => patchSection(s.id, { description: e.target.value })}
                />
              </div>
              {showErrors && title && <FieldError id={`sec-${s.id}-error`}>{title}</FieldError>}
              {empty.has(s.id) && <FieldError>{TEXTS.adminForm.emptySection}</FieldError>}
              <ItemEditor
                items={items}
                onChange={onItems}
                showErrors={showErrors}
                formVersionId={formVersionId}
                sections={sections}
                sectionId={s.id}
                published={published}
                original={original}
                emptyText={T.sectionEmpty}
              />
            </div>
          );
        })}
      {!custom && (
        <div>
          <Button variant="outline" className="h-11 sm:h-9" onClick={addSection}>
            <Plus aria-hidden />
            {TEXTS.adminForm.addSection}
          </Button>
        </div>
      )}
      <JsonEditor def={def} onChange={onDef} onValid={onValid} />
    </div>
  );

  return (
    <div className="space-y-6">
      <h2 ref={headingRef} tabIndex={-1} className="text-lg font-bold outline-none">
        {T.itemsStepTitle}
      </h2>
      <Tabs defaultValue="edit">
        <TabsList aria-label={T.itemsTabs}>
          <TabsTrigger value="edit">{TEXTS.common.edit}</TabsTrigger>
          {!custom && <TabsTrigger value="order">{T.sortTabLabel}</TabsTrigger>}
          <TabsTrigger value="preview">{TEXTS.adminForm.previewStep}</TabsTrigger>
        </TabsList>
        <TabsContent value="edit" className="pt-4">
          <Section title={T.itemsTab}>{editor}</Section>
        </TabsContent>
        {!custom && (
          <TabsContent value="order" className="pt-4">
            <ItemOrder
              items={items}
              sections={sections}
              onChange={onItems}
              published={published}
              original={original}
            />
          </TabsContent>
        )}
        <TabsContent value="preview" className="pt-4">
          {custom ? (
            <Notice>{T.noPreviewNotice}</Notice>
          ) : (
            <FormPreview
              name={name}
              schema={def.schema}
              uiSchema={def.uiSchema}
              formVersionId={formVersionId}
              confirming={confirming}
              data={preview}
              onData={onPreview}
            />
          )}
        </TabsContent>
      </Tabs>
    </div>
  );
}
