import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
  Bold,
  Heading,
  Link as LinkIcon,
  List,
  ListOrdered,
  Redo2,
  Table as TableIcon,
  Undo2,
} from 'lucide-react';
import {
  Editor,
  editorViewCtx,
  editorViewOptionsCtx,
  defaultValueCtx,
  remarkStringifyOptionsCtx,
  rootCtx,
  commandsCtx,
  type CmdKey,
} from '@milkdown/kit/core';
import {
  commonmark,
  emphasisStarInputRule,
  emphasisUnderscoreInputRule,
  remarkPreserveEmptyLinePlugin,
  toggleStrongCommand,
  turnIntoTextCommand,
  wrapInBulletListCommand,
  wrapInHeadingCommand,
  wrapInOrderedListCommand,
  liftListItemCommand,
} from '@milkdown/kit/preset/commonmark';
import { gfm, insertTableCommand } from '@milkdown/kit/preset/gfm';
import { clipboard } from '@milkdown/kit/plugin/clipboard';
import { history, redoCommand, undoCommand } from '@milkdown/kit/plugin/history';
import { redoDepth, undoDepth } from '@milkdown/kit/prose/history';
import { Plugin, TextSelection, type EditorState } from '@milkdown/kit/prose/state';
import {
  addColumnAfter,
  addRowAfter,
  deleteColumn,
  deleteRow,
  deleteTable,
  isInTable,
} from '@milkdown/kit/prose/tables';
import type { EditorView } from '@milkdown/kit/prose/view';
import { $prose, $remark, getMarkdown, replaceAll } from '@milkdown/kit/utils';
import {
  Button,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
} from '@kosensai/ui';
import { normalizeUrl } from '@/lib/markdownLink';
import { CJK_PLUGINS } from '@/lib/markdownPlugins';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.markdownEditor;

/**
 * 使わない拡張。
 * - 空の段落を <br /> で残すもの（生の HTML は表示されない）
 * - 打った *文字* と _文字_ を斜体に変えるもの（2*3*4 のような式が化ける）
 */
const UNUSED = [
  ...remarkPreserveEmptyLinePlugin,
  emphasisStarInputRule,
  emphasisUnderscoreInputRule,
];

/** ツールバーに出す、今の場所の状態 */
type Status = {
  bold: boolean;
  heading: boolean;
  bullet: boolean;
  ordered: boolean;
  link: boolean;
  table: boolean;
  /** 表の見出しの行にいる（見出しの行は消せない） */
  headerRow: boolean;
  undo: boolean;
  redo: boolean;
};
const IDLE: Status = {
  bold: false,
  heading: false,
  bullet: false,
  ordered: false,
  link: false,
  table: false,
  headerRow: false,
  undo: false,
  redo: false,
};

function statusOf(state: EditorState): Status {
  const { $from, from, to, empty } = state.selection;
  const mark = (name: string) => {
    const type = state.schema.marks[name];
    if (!type) return false;
    return empty
      ? !!type.isInSet(state.storedMarks ?? $from.marks())
      : state.doc.rangeHasMark(from, to, type);
  };
  const up: string[] = [];
  for (let d = $from.depth; d > 0; d--) up.push($from.node(d).type.name);
  const list = up.find((n) => n === 'bullet_list' || n === 'ordered_list');
  return {
    bold: mark('strong'),
    heading: up.includes('heading'),
    bullet: list === 'bullet_list',
    ordered: list === 'ordered_list',
    link: mark('link'),
    table: isInTable(state),
    headerRow: up.includes('table_header_row'),
    undo: undoDepth(state) > 0,
    redo: redoDepth(state) > 0,
  };
}

/** 選んだ範囲。何も選ばずリンクの中にいれば、そのリンク全体 */
function linkRange(state: EditorState): { from: number; to: number; href: string } {
  const { from, to, empty, $from } = state.selection;
  const type = state.schema.marks.link!;
  const at = type.isInSet($from.marks());
  if (!empty) {
    let href = '';
    state.doc.nodesBetween(from, to, (n) => {
      href ||= (type.isInSet(n.marks)?.attrs.href as string | undefined) ?? '';
    });
    return { from, to, href };
  }
  if (!at) return { from, to, href: '' };
  let start = from;
  let end = to;
  $from.parent.forEach((n, offset) => {
    const a = $from.start() + offset;
    const b = a + n.nodeSize;
    if (a <= from && from <= b && at.isInSet(n.marks)) {
      start = a;
      end = b;
    }
  });
  return { from: start, to: end, href: at.attrs.href as string };
}

/** 見た目は受信箱の表示（MarkdownBody）に合わせる */
const CONTENT = cn(
  'min-h-32 max-h-[60vh] overflow-y-auto px-3 py-2 text-base leading-relaxed whitespace-pre-wrap outline-none sm:text-sm',
  '[overflow-wrap:anywhere] [&>*+*]:mt-2',
  '[&_:is(h1,h2,h3)]:text-base [&_:is(h1,h2,h3,h4,h5,h6)]:font-bold',
  '[&_ul]:list-disc [&_ul]:pl-5 [&_ol]:list-decimal [&_ol]:pl-5 [&_strong]:font-bold',
  '[&_a]:text-primary [&_a]:font-medium [&_a]:underline [&_a]:underline-offset-2',
  '[&_blockquote]:border-border [&_blockquote]:text-muted-foreground [&_blockquote]:border-l-4 [&_blockquote]:pl-3',
  '[&_hr]:border-border [&_:is(pre,code)]:bg-muted [&_:is(pre,code)]:rounded [&_code]:px-1 [&_code]:font-mono [&_pre]:p-3',
  '[&_table]:border-collapse [&_table]:text-sm',
  '[&_:is(th,td)]:border-border [&_:is(th,td)]:min-w-16 [&_:is(th,td)]:border [&_:is(th,td)]:px-2 [&_:is(th,td)]:py-1',
  '[&_th]:bg-muted [&_th]:text-left [&_th]:font-bold [&_.selectedCell]:bg-accent',
);

export type MarkdownVisualProps = {
  /** 見出し（Label）の id */
  labelledBy: string;
  describedBy?: string;
  value: string;
  onChange: (markdown: string) => void;
};

/**
 * 見たままの編集（Milkdown）。中身は Markdown のまま持ち、変えたときだけ書き戻す（開いただけでは変えない）。
 * 重いので MarkdownEditor から lazy で読む。
 */
export default function MarkdownVisual({
  labelledBy,
  describedBy,
  value,
  onChange,
}: MarkdownVisualProps) {
  const root = useRef<HTMLDivElement>(null);
  const editor = useRef<Editor | null>(null);
  // エディタの中にある Markdown（親の value と違えば、外で変えられた）
  const current = useRef(value);
  const loading = useRef(false);
  const latest = useRef({ value, onChange });
  const [status, setStatus] = useState(IDLE);
  const [linking, setLinking] = useState<{ href: string; needsText: boolean } | null>(null);

  useEffect(() => {
    latest.current = { value, onChange };
    if (editor.current && value !== current.current) load(editor.current, value);
  }, [value, onChange]);

  const load = (e: Editor, text: string) => {
    loading.current = true;
    e.action(replaceAll(text, true));
    loading.current = false;
    current.current = text;
  };

  useEffect(() => {
    let alive = true;
    const watch = $prose(
      (ctx) =>
        new Plugin({
          view: () => ({
            update: (view, prev) => {
              if (!alive) return;
              const next = statusOf(view.state);
              setStatus((s) =>
                (Object.keys(next) as (keyof Status)[]).every((k) => s[k] === next[k]) ? s : next,
              );
              if (loading.current || prev.doc.eq(view.state.doc)) return;
              current.current = getMarkdown()(ctx).trim();
              latest.current.onChange(current.current);
            },
          }),
        }),
    );
    const start = latest.current.value;
    current.current = start;
    const made = Editor.make()
      .config((ctx) => {
        ctx.set(rootCtx, root.current);
        ctx.set(defaultValueCtx, start);
        ctx.update(remarkStringifyOptionsCtx, (o) => ({
          ...o,
          bullet: '-' as const,
          rule: '-' as const,
          // 改行は、そのまま改行にする（表示の remark-breaks と同じ）
          handlers: { ...o.handlers, break: () => '\n' },
        }));
        ctx.update(editorViewOptionsCtx, (o) => ({
          ...o,
          attributes: {
            role: 'textbox',
            'aria-multiline': 'true',
            'aria-labelledby': labelledBy,
            ...(describedBy ? { 'aria-describedby': describedBy } : {}),
            class: CONTENT,
          },
          // 画像は本文に入れられない（添付で送る）
          transformPastedHTML: (html) => html.replace(/<img\b[^>]*>/gi, ''),
        }));
      })
      .use(commonmark.filter((p) => !UNUSED.some((x) => x === p)))
      .use(gfm)
      .use(CJK_PLUGINS.map((p, i) => $remark(`cjk${i}`, () => p)).flat())
      .use(history)
      .use(clipboard)
      .use(watch)
      .create();
    void made.then((e) => {
      if (!alive) return;
      editor.current = e;
      if (latest.current.value !== current.current) load(e, latest.current.value);
    });
    return () => {
      alive = false;
      editor.current = null;
      void made.then((e) => e.destroy());
    };
  }, [labelledBy, describedBy]);

  const withView = (fn: (view: EditorView) => void) =>
    editor.current?.action((ctx) => {
      const view = ctx.get(editorViewCtx);
      fn(view);
      view.focus();
    });
  const command = <P,>(key: CmdKey<P>, payload?: P) =>
    editor.current?.action((ctx) => {
      ctx.get(commandsCtx).call(key, payload);
      ctx.get(editorViewCtx).focus();
    });
  const prose = (cmd: (s: EditorState, d: EditorView['dispatch']) => boolean) =>
    withView((v) => void cmd(v.state, v.dispatch));

  const openLink = () =>
    editor.current?.action((ctx) => {
      const { from, to, href } = linkRange(ctx.get(editorViewCtx).state);
      setLinking({ href, needsText: from === to });
    });

  /** リンクを付ける。href が null なら外す */
  const applyLink = (href: string | null, text: string) => {
    setLinking(null);
    // 閉じたダイアログが元のボタンにフォーカスを戻したあとで、本文に戻す
    setTimeout(() =>
      withView((v) => {
        const { schema, tr } = v.state;
        const type = schema.marks.link!;
        const r = linkRange(v.state);
        if (href === null) tr.removeMark(r.from, r.to, type);
        else if (r.from === r.to) {
          tr.insert(r.from, schema.text(text, [type.create({ href })]));
          tr.setSelection(TextSelection.create(tr.doc, r.from + text.length));
        } else tr.removeMark(r.from, r.to, type).addMark(r.from, r.to, type.create({ href }));
        v.dispatch(tr.removeStoredMark(type));
      }),
    );
  };

  const list = (kind: 'bullet' | 'ordered') => {
    if (status[kind]) command(liftListItemCommand.key);
    else command(kind === 'bullet' ? wrapInBulletListCommand.key : wrapInOrderedListCommand.key);
  };

  return (
    <div className="border-input focus-within:border-ring focus-within:ring-ring/50 rounded-md border focus-within:ring-2">
      <div
        role="toolbar"
        aria-label={T.toolbar}
        className="flex flex-wrap items-center gap-1 border-b p-1"
      >
        <Tool
          label={T.heading}
          pressed={status.heading}
          onClick={() =>
            status.heading ? command(turnIntoTextCommand.key) : command(wrapInHeadingCommand.key, 2)
          }
        >
          <Heading />
        </Tool>
        <Tool label={T.bold} pressed={status.bold} onClick={() => command(toggleStrongCommand.key)}>
          <Bold />
        </Tool>
        <Tool label={T.bullet} pressed={status.bullet} onClick={() => list('bullet')}>
          <List />
        </Tool>
        <Tool label={T.ordered} pressed={status.ordered} onClick={() => list('ordered')}>
          <ListOrdered />
        </Tool>
        <Tool label={T.link} pressed={status.link} onClick={openLink}>
          <LinkIcon />
        </Tool>
        <Tool
          label={T.table}
          disabled={status.table}
          onClick={() => command(insertTableCommand.key, { row: 3, col: 2 })}
        >
          <TableIcon />
        </Tool>
        <span aria-hidden className="bg-border mx-1 h-6 w-px" />
        <Tool label={T.undo} disabled={!status.undo} onClick={() => command(undoCommand.key)}>
          <Undo2 />
        </Tool>
        <Tool label={T.redo} disabled={!status.redo} onClick={() => command(redoCommand.key)}>
          <Redo2 />
        </Tool>
      </div>
      {status.table && (
        <div
          role="toolbar"
          aria-label={T.tableToolbar}
          className="flex flex-wrap gap-1 border-b p-1"
        >
          {(
            [
              [T.addRow, addRowAfter, false],
              [T.addColumn, addColumnAfter, false],
              [T.deleteRow, deleteRow, status.headerRow],
              [T.deleteColumn, deleteColumn, false],
              [T.deleteTable, deleteTable, false],
            ] as const
          ).map(([label, cmd, disabled]) => (
            <Button
              key={label}
              type="button"
              size="sm"
              variant="ghost"
              className="h-11 sm:h-8"
              disabled={disabled}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => prose(cmd)}
            >
              {label}
            </Button>
          ))}
        </div>
      )}
      <div ref={root} />
      {linking && <LinkDialog {...linking} onApply={applyLink} onClose={() => setLinking(null)} />}
    </div>
  );
}

function Tool({
  label,
  pressed,
  disabled,
  onClick,
  children,
}: {
  label: string;
  pressed?: boolean;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      type="button"
      size="icon"
      variant={pressed ? 'secondary' : 'ghost'}
      className="size-11 sm:size-8"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      // 押しても、本文の選択とスマホのキーボードをそのままにする
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
    >
      {children}
    </Button>
  );
}

function LinkDialog({
  href,
  needsText,
  onApply,
  onClose,
}: {
  href: string;
  needsText: boolean;
  onApply: (href: string | null, text: string) => void;
  onClose: () => void;
}) {
  const [url, setUrl] = useState(href);
  const [text, setText] = useState('');
  const [bad, setBad] = useState(false);
  const submit = () => {
    const ok = normalizeUrl(url);
    if (ok === null) return setBad(true);
    onApply(ok, text.trim() || url.trim());
  };
  // Enter で決める。外側のフォームを送らないよう、form は使わない
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault();
      submit();
    }
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{T.link}</DialogTitle>
          <DialogDescription>{T.linkHelp}</DialogDescription>
        </DialogHeader>
        {needsText && (
          <div className="space-y-2">
            <Label htmlFor="md-link-text">{T.linkText}</Label>
            <Input
              id="md-link-text"
              value={text}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={onKeyDown}
            />
          </div>
        )}
        <div className="space-y-2">
          <Label htmlFor="md-link-url">{T.linkUrl}</Label>
          <Input
            id="md-link-url"
            inputMode="url"
            placeholder="https://"
            value={url}
            aria-invalid={bad}
            aria-describedby={bad ? 'md-link-error' : undefined}
            onChange={(e) => {
              setUrl(e.target.value);
              setBad(false);
            }}
            onKeyDown={onKeyDown}
          />
          {bad && (
            <p id="md-link-error" role="alert" className="text-destructive text-sm">
              {T.linkBad}
            </p>
          )}
        </div>
        <DialogFooter>
          {href !== '' && (
            <Button type="button" variant="outline" onClick={() => onApply(null, '')}>
              {T.unlink}
            </Button>
          )}
          <Button type="button" onClick={submit}>
            {T.linkApply}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
