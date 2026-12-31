import { useState } from 'react';
import { Label, Textarea } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsJsonPayloadEditor;

/** JSON の文字列を、オブジェクトに読む。オブジェクトでなければ null（11-FR-01 の custom） */
export function parseJsonObject(text: string): Record<string, unknown> | null {
  try {
    const v: unknown = JSON.parse(text);
    return v !== null && typeof v === 'object' && !Array.isArray(v)
      ? (v as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

/**
 * 専用画面（custom）の提出の編集（11-FR-01）。中身は JSON のオブジェクトで、様式のスキーマで検査する。
 * 読めない JSON は、保存せずに画面で知らせる（直すまで、今の内容は残る）。
 */
export function JsonPayloadEditor({
  value,
  disabled,
  onChange,
  serverErrors,
}: {
  value: Record<string, unknown>;
  disabled?: boolean;
  /** 読めた JSON のオブジェクトだけ渡す */
  onChange: (next: Record<string, unknown>) => void;
  /** 提出時の検査の文（項目ごと。画面が文にする） */
  serverErrors?: string[];
}) {
  const [text, setText] = useState(() => JSON.stringify(value, null, 2));
  const [invalid, setInvalid] = useState(false);
  return (
    <div className="space-y-2">
      <Label htmlFor="payload-json">{T.jsonContentLabel}</Label>
      <Textarea
        id="payload-json"
        className="min-h-64 font-mono text-sm"
        spellCheck={false}
        disabled={disabled}
        aria-invalid={invalid || undefined}
        value={text}
        onChange={(e) => {
          const t = e.target.value;
          setText(t);
          const obj = parseJsonObject(t);
          setInvalid(obj === null);
          if (obj !== null) onChange(obj);
        }}
      />
      {invalid && (
        <p role="alert" className="text-destructive text-sm">
          {T.jsonShapeError}
        </p>
      )}
      {serverErrors && serverErrors.length > 0 && (
        <ul className="text-destructive list-disc pl-5 text-sm">
          {serverErrors.map((m, i) => (
            <li key={i}>{m}</li>
          ))}
        </ul>
      )}
    </div>
  );
}
