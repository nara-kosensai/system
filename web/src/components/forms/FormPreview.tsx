import { TEXTS } from '@/lib/texts';
import { useMemo, useState } from 'react';
import { Button } from '@kosensai/ui';
import { Eye } from 'lucide-react';
import { FormPages } from '@/components/forms/FormPages';
import { asNode, fieldsOf, setIn, type Path } from '@/lib/forms/schema';
import { pagesOf } from '@/lib/forms/sections';
import { FormContext, type FormCtx } from './FormContext';

const T = TEXTS.formsFormPreview;

/**
 * 回答者の画面のプレビュー（SPEC-11 11-FR-05・80）。団体の提出の画面と同じ部品で、定義どおりに出す。
 * 編集の画面と見間違えないように、色と枠を変え、ヘッダーに「入力は保存されません」を出す。
 * 値は data と onData で親が持つ（タブを切り替えても残る）。条件つきの項目は入力に応じて出たり消えたりする。
 */
export function FormPreview({
  name,
  schema,
  uiSchema,
  formVersionId,
  confirming,
  data,
  onData,
}: {
  name: string;
  schema: Record<string, unknown>;
  uiSchema?: Record<string, unknown>;
  formVersionId: string;
  /** 提出前の確認がある（最後のボタンを「確認をはじめる」にする） */
  confirming: boolean;
  data: Record<string, unknown>;
  onData: (next: Record<string, unknown>) => void;
}) {
  const [index, setIndex] = useState(0);
  const ui = useMemo(() => uiSchema ?? {}, [uiSchema]);
  const pages = useMemo(() => pagesOf(ui, fieldsOf(asNode(schema), ui, data)), [schema, ui, data]);
  const ctx: FormCtx = {
    data,
    editable: true,
    preview: true,
    setAt: (path: Path, value: unknown) =>
      onData(setIn(data, path, value) as Record<string, unknown>),
    errors: {},
    marked: new Set(),
    formVersionId,
  };
  return (
    <section
      aria-label={TEXTS.adminForm.preview}
      className="rounded-xl border-2 border-dashed border-amber-500/60 bg-amber-50/60 p-3 dark:bg-amber-950/20"
    >
      <header className="mb-3 flex flex-wrap items-center gap-2 rounded-md bg-amber-100/80 px-3 py-2 text-sm dark:bg-amber-900/40">
        <Eye aria-hidden className="size-4 shrink-0" />
        <span className="font-bold">{TEXTS.adminForm.preview}</span>
        <span className="text-muted-foreground ml-auto text-xs">{TEXTS.formPreview.notSaved}</span>
      </header>
      <div className="bg-card space-y-6 rounded-lg border p-4 shadow-sm">
        <h3 className="text-xl font-bold break-words">{name.trim() || T.unnamedField}</h3>
        <FormContext.Provider value={ctx}>
          <FormPages
            pages={pages}
            index={index}
            onIndex={setIndex}
            end={
              <Button className="h-11" disabled>
                {confirming ? TEXTS.submission.startConfirm : TEXTS.common.submit}
              </Button>
            }
          />
        </FormContext.Provider>
      </div>
    </section>
  );
}
