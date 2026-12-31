import { useState } from 'react';
import { Label, Textarea } from '@kosensai/ui';
import { parseSchemaText } from '@/lib/documentsAdmin';
import { FieldError } from './fields';
import type { Definition } from './model';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminformJsonEditor;

/**
 * 定義の JSON の直接の編集（条件つきの項目・表の要約など、画面で作れない形のため）。
 * 正しい形になったときだけ反映する。セクション（ui:sections）も UI Schema の中で往復する。
 */
export function JsonEditor({
  def,
  onChange,
  onValid,
}: {
  def: Definition;
  onChange: (d: Definition) => void;
  onValid: (ok: boolean) => void;
}) {
  // 直している間だけ文字を持つ（項目の側で直した内容は、いつも def から出す）
  const [draft, setDraft] = useState<{ schema: string; uiSchema: string } | null>(null);
  const text = draft ?? {
    schema: JSON.stringify(def.schema, null, 2),
    uiSchema: JSON.stringify(def.uiSchema, null, 2),
  };
  const parsed = { schema: parseSchemaText(text.schema), uiSchema: parseSchemaText(text.uiSchema) };

  const edit = (key: keyof Definition, value: string) => {
    const next = { ...text, [key]: value };
    setDraft(next);
    const s = parseSchemaText(next.schema);
    const u = parseSchemaText(next.uiSchema);
    onValid(s.ok && u.ok);
    if (s.ok && u.ok) onChange({ schema: s.value, uiSchema: u.value });
  };
  const area = (key: keyof Definition, label: string, rows: number) => {
    const p = parsed[key];
    return (
      <div className="grid gap-1.5">
        <Label htmlFor={`fm-json-${key}`}>{label}</Label>
        <Textarea
          id={`fm-json-${key}`}
          rows={rows}
          spellCheck={false}
          value={text[key]}
          onChange={(e) => edit(key, e.target.value)}
          onBlur={() => parsed.schema.ok && parsed.uiSchema.ok && setDraft(null)}
          aria-invalid={!p.ok}
          aria-describedby={p.ok ? undefined : `fm-json-${key}-error`}
          className="font-mono text-sm"
        />
        {!p.ok && <FieldError id={`fm-json-${key}-error`}>{p.error}</FieldError>}
      </div>
    );
  };
  return (
    <details>
      <summary className="text-muted-foreground min-h-11 cursor-pointer py-2.5 text-sm">
        {T.jsonAdvanced}
      </summary>
      <div className="space-y-4 pt-2">
        {area('schema', TEXTS.adminForm.itemDefinition, 14)}
        {area('uiSchema', T.uiSchemaLabel, 8)}
      </div>
    </details>
  );
}
