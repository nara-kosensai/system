import { createElement, type HTMLAttributes, type ReactNode } from 'react';
import { Link } from 'react-router';
import ReactMarkdown, { type Components, type ExtraProps } from 'react-markdown';
import remarkBreaks from 'remark-breaks';
import remarkGfm from 'remark-gfm';
import { inboxLink } from '@/lib/inbox';
import { CJK_PLUGINS } from '@/lib/markdownPlugins';
import { cn } from '@kosensai/ui';

// 生の HTML は出さない（rehype-raw を入れない）。文字は文字のまま、改行はそのまま改行

const LINK = 'text-primary font-medium underline underline-offset-2';

/** リンク。アプリの画面は Link、別のサイトは別のタブ、使えない行き先は文字だけ */
function MdLink({ href, children }: { href?: string; children?: ReactNode }) {
  if (href && /^(mailto|tel):/i.test(href))
    return (
      <a href={href} className={LINK}>
        {children}
      </a>
    );
  const link = inboxLink(href ?? '');
  if (!link) return <span>{children}</span>;
  return link.kind === 'app' ? (
    <Link to={link.href} className={LINK}>
      {children}
    </Link>
  ) : (
    <a href={link.href} target="_blank" rel="noopener noreferrer" className={LINK}>
      {children}
    </a>
  );
}

/** 要素を、決まった Tailwind のクラスで作る（react-markdown の node は DOM へ渡さない） */
const el =
  (tag: string, cls: string) =>
  ({ node: _node, className, ...rest }: HTMLAttributes<HTMLElement> & ExtraProps) =>
    createElement(tag, { ...rest, className: cn(cls, className) });

const components: Components = {
  // 見出しは本文の中なので、画面の題名より大きくしない（h3 以下）
  h1: el('h3', 'text-base font-bold'),
  h2: el('h3', 'text-base font-bold'),
  h3: el('h3', 'text-base font-bold'),
  h4: el('h4', 'text-sm font-bold'),
  h5: el('h4', 'text-sm font-bold'),
  h6: el('h4', 'text-sm font-bold'),
  p: el('p', 'leading-relaxed'),
  ul: el('ul', 'list-disc space-y-1 pl-5'),
  ol: el('ol', 'list-decimal space-y-1 pl-5'),
  li: el('li', ''),
  blockquote: el('blockquote', 'border-border border-l-4 pl-3 text-muted-foreground'),
  hr: el('hr', 'border-border my-2'),
  strong: el('strong', 'font-bold'),
  del: el('del', ''),
  // 表・コードは横にはみ出さず、枠の中で横に送る
  table: ({ node: _node, ...rest }) => (
    <div className="overflow-x-auto">
      <table className="border-border border-collapse border text-sm" {...rest} />
    </div>
  ),
  th: el('th', 'border-border border bg-muted px-2 py-1 text-left font-bold'),
  td: el('td', 'border-border border px-2 py-1'),
  pre: el('pre', 'bg-muted max-w-full overflow-x-auto rounded p-3 text-sm leading-relaxed'),
  // 文の中の `コード` は地色をつける（囲んだコードは pre の枠に任せる）
  code: ({ node: _node, className, ...rest }) => {
    const block = className?.startsWith('language-') ?? false;
    return (
      <code
        {...rest}
        className={cn('font-mono text-[0.9em]', !block && 'bg-muted rounded px-1', className)}
      />
    );
  },
  a: ({ node: _node, href, children }) => <MdLink href={href}>{children}</MdLink>,
  // 画像は表示せず、代わりの文（説明）をリンクにする
  img: ({ node: _node, src, alt }) => {
    const text = alt || src || '';
    return <MdLink href={typeof src === 'string' ? src : undefined}>{text}</MdLink>;
  },
};

/** Markdown の本文（Markdown.tsx から lazy で読む） */
export default function MarkdownBody({ text, className }: { text: string; className?: string }) {
  return (
    <div className={cn('space-y-2 text-sm [overflow-wrap:anywhere]', className)}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkBreaks, ...CJK_PLUGINS]}
        components={components}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
