import { useEffect, useState } from 'react';
import { PdfView } from '@/components/PdfView';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.pdfView;

/**
 * PDF を画面の中に出す。src は選んだファイル（送る前の確認。サーバーには送らない）か、同じオリジンの URL。
 * iframe は CSP（frame-src・frame-ancestors）で止まり、スマホでも出ないので、中身を読んで PdfView で描く。
 */
export function PdfPreview({
  src,
  title,
  className,
}: {
  src: Blob | string;
  title: string;
  className?: string;
}) {
  const [data, setData] = useState<Uint8Array | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const ctrl = new AbortController();
    setData(null);
    setFailed(false);
    const read = async () => {
      if (typeof src !== 'string') return src.arrayBuffer();
      const res = await fetch(src, { signal: ctrl.signal });
      if (!res.ok) throw new Error(`http-${res.status}`);
      return res.arrayBuffer();
    };
    read().then(
      (buf) => {
        if (!ctrl.signal.aborted) setData(new Uint8Array(buf));
      },
      () => {
        if (!ctrl.signal.aborted) setFailed(true);
      },
    );
    return () => ctrl.abort();
  }, [src]);

  return (
    <div className={`min-w-0 ${className ?? ''}`}>
      {failed ? (
        <p role="alert" className="text-destructive p-4 text-sm">
          {T.loadFailed}
        </p>
      ) : data ? (
        <PdfView data={data} title={title} />
      ) : (
        <p className="text-muted-foreground p-4 text-sm">{T.loading}</p>
      )}
    </div>
  );
}
