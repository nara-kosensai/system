import { lazy, Suspense } from 'react';

// 本文の Markdown は重いので、読み込むまでは素の文を出す（react-markdown は MarkdownBody の中だけ）
const MarkdownBody = lazy(() => import('./MarkdownBody'));

/** お知らせなどの本文（Markdown）。生の HTML と画像は使わない（12-FR-35） */
export function Markdown({ text, className }: { text: string; className?: string }) {
  return (
    <Suspense
      fallback={<div className={`break-words whitespace-pre-wrap ${className ?? ''}`}>{text}</div>}
    >
      <MarkdownBody text={text} className={className} />
    </Suspense>
  );
}
