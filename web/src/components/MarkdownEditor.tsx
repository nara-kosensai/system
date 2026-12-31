import {
  type ComponentType,
  lazy,
  type ReactNode,
  Suspense,
  useCallback,
  useDeferredValue,
  useEffect,
  useId,
  useState,
} from 'react';
import { Label, Tabs, TabsList, TabsTrigger, Textarea } from '@kosensai/ui';
import { Markdown } from '@/components/Markdown';
import type { MarkdownVisualProps } from '@/components/MarkdownVisual';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.markdownEditor;

/** 見たままの編集が読み込めないとき（更新の直後・電波が弱いとき）は、書きかけを失わず Markdown の編集に替える */
type VisualProps = MarkdownVisualProps & { onUnavailable: () => void };
function Unavailable({ onUnavailable }: VisualProps) {
  useEffect(onUnavailable, [onUnavailable]);
  return null;
}
const Visual = lazy<ComponentType<VisualProps>>(() =>
  import('./MarkdownVisual').catch(() => ({ default: Unavailable })),
);

type Mode = 'visual' | 'markdown';
const KEY = 'markdown-editor-mode';
const savedMode = (): Mode => {
  try {
    return localStorage.getItem(KEY) === 'markdown' ? 'markdown' : 'visual';
  } catch {
    return 'visual';
  }
};

/** Markdown の本文の入力。見たまま（WYSIWYG）と、記号で書く（すぐ横にプレビュー）を切り替える */
export function MarkdownEditor({
  label,
  value,
  onChange,
  footer,
}: {
  label: string;
  value: string;
  onChange: (markdown: string) => void;
  /** 右下に出すもの（文字数など） */
  footer?: ReactNode;
}) {
  const id = useId();
  const [mode, setMode] = useState(savedMode);
  const [failed, setFailed] = useState(false);
  const preview = useDeferredValue(value);
  const shown: Mode = failed ? 'markdown' : mode;

  const onUnavailable = useCallback(() => setFailed(true), []);

  const choose = (m: Mode) => {
    setMode(m);
    try {
      localStorage.setItem(KEY, m);
    } catch {
      // 覚えられなくても、切り替えはできる
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Label id={`${id}-label`} htmlFor={shown === 'markdown' ? id : undefined}>
          {label}
        </Label>
        <Tabs value={shown} onValueChange={(v) => choose(v as Mode)}>
          <TabsList aria-label={T.mode}>
            <TabsTrigger value="visual" disabled={failed}>
              {T.visual}
            </TabsTrigger>
            <TabsTrigger value="markdown">{T.markdown}</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>
      {failed && <p className="text-muted-foreground text-sm">{T.unavailable}</p>}
      {shown === 'visual' ? (
        <Suspense
          fallback={
            <div className="text-muted-foreground min-h-44 rounded-md border p-3 text-sm">
              {T.loading}
            </div>
          }
        >
          <Visual
            labelledBy={`${id}-label`}
            describedBy={`${id}-help`}
            value={value}
            onChange={onChange}
            onUnavailable={onUnavailable}
          />
        </Suspense>
      ) : (
        <div className="grid gap-2 md:grid-cols-2">
          <Textarea
            id={id}
            aria-describedby={`${id}-help`}
            rows={8}
            value={value}
            onChange={(e) => onChange(e.target.value)}
          />
          <section
            aria-label={T.preview}
            className="bg-muted/30 max-h-[60vh] min-h-24 overflow-y-auto rounded-md border p-3"
          >
            <p className="text-muted-foreground mb-2 text-xs">{T.preview}</p>
            {preview.trim() !== '' && <Markdown text={preview} />}
          </section>
        </div>
      )}
      <div className="text-muted-foreground flex flex-wrap justify-between gap-2 text-xs">
        <span id={`${id}-help`}>{shown === 'visual' ? T.visualHelp : T.markdownHelp}</span>
        {footer}
      </div>
    </div>
  );
}
