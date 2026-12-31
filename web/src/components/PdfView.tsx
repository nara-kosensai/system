import { useEffect, useRef, useState } from 'react';
import { Button } from '@kosensai/ui';
import { Minus, Plus } from 'lucide-react';
import type { PDFDocumentLoadingTask, PDFDocumentProxy, RenderTask } from 'pdfjs-dist';
import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import { TEXTS } from '@/lib/texts';

// PDF は iframe で出さず（スマホの Chrome は出せない）、pdf.js で canvas に描く。読み込みは使うときだけ
type Pdfjs = typeof import('pdfjs-dist/legacy/build/pdf.mjs');
let pdfjsLoading: Promise<Pdfjs> | undefined;
function loadPdfjs(): Promise<Pdfjs> {
  pdfjsLoading ??= import('pdfjs-dist/legacy/build/pdf.mjs').then((m) => {
    m.GlobalWorkerOptions.workerSrc = workerUrl;
    return m;
  });
  return pdfjsLoading;
}

const T = TEXTS.pdfView;
const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 2.5, 3];
const DEFAULT_ZOOM = ZOOMS.indexOf(1);
/** 画面の細かさ（端末の密度）は2倍までにする */
const MAX_DPR = 2;

type Size = { w: number; h: number };

/** PDF を縦に並べて表示する。見えているページだけを描き、離れたページの canvas は外す */
export function PdfView({ data, title }: { data: Uint8Array; title: string }) {
  const boxRef = useRef<HTMLDivElement>(null);
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [sizes, setSizes] = useState<Size[]>([]);
  const [error, setError] = useState('');
  const [zoomIndex, setZoomIndex] = useState(DEFAULT_ZOOM);
  const [boxWidth, setBoxWidth] = useState(0);
  const [visible, setVisible] = useState<ReadonlySet<number>>(new Set());
  const zoom = ZOOMS[zoomIndex] ?? 1;

  // 読み込み（外すときに止める）
  useEffect(() => {
    let alive = true;
    let task: PDFDocumentLoadingTask | undefined;
    setDoc(null);
    setSizes([]);
    setError('');
    loadPdfjs()
      .then(async (pdfjs) => {
        if (!alive) return;
        const base = import.meta.env.BASE_URL;
        task = pdfjs.getDocument({
          data: data.slice(),
          cMapUrl: `${base}pdfjs/cmaps/`,
          cMapPacked: true,
          standardFontDataUrl: `${base}pdfjs/standard_fonts/`,
          // JS の代わり（wasm は使わない）
          useWasm: false,
          wasmUrl: `${base}pdfjs/wasm/`,
        });
        const d = await task.promise;
        if (!alive) return;
        const list: Size[] = [];
        for (let n = 1; n <= d.numPages; n++) {
          const page = await d.getPage(n);
          const v = page.getViewport({ scale: 1 });
          list.push({ w: v.width, h: v.height });
          page.cleanup();
        }
        if (!alive) return;
        setSizes(list);
        setDoc(d);
      })
      .catch((e: unknown) => {
        if (alive) setError(errorText(e));
      });
    return () => {
      alive = false;
      void task?.destroy();
    };
  }, [data]);

  // 枠の幅に合わせる
  useEffect(() => {
    const el = boxRef.current;
    if (!el) return;
    const update = () => setBoxWidth(el.clientWidth);
    update();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // 見えているページ（少し手前から用意する）
  useEffect(() => {
    const root = boxRef.current;
    if (!doc || !root || typeof IntersectionObserver === 'undefined') return;
    const io = new IntersectionObserver(
      (entries) =>
        setVisible((cur) => {
          const next = new Set(cur);
          for (const e of entries) {
            const n = Number((e.target as HTMLElement).dataset.page);
            if (e.isIntersecting) next.add(n);
            else next.delete(n);
          }
          return next;
        }),
      { root, rootMargin: '400px 0px' },
    );
    root.querySelectorAll('[data-page]').forEach((el) => io.observe(el));
    return () => io.disconnect();
  }, [doc, sizes.length]);

  const cssWidth = Math.max(200, Math.floor(((boxWidth || 600) - 16) * zoom));

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-11 sm:h-8"
          disabled={!doc || zoomIndex === 0}
          onClick={() => setZoomIndex((i) => Math.max(0, i - 1))}
        >
          <Minus aria-hidden />
          {T.zoomOut}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-11 sm:h-8"
          disabled={!doc || zoomIndex === ZOOMS.length - 1}
          onClick={() => setZoomIndex((i) => Math.min(ZOOMS.length - 1, i + 1))}
        >
          <Plus aria-hidden />
          {T.zoomIn}
        </Button>
        <span className="text-muted-foreground">
          {doc ? T.pagesRoundPercent(T.pages(sizes.length), Math.round(zoom * 100)) : ''}
        </span>
      </div>
      <div
        ref={boxRef}
        role="region"
        aria-label={title}
        className="bg-muted min-h-0 flex-1 overflow-auto rounded"
      >
        {error ? (
          <p role="alert" className="text-destructive p-4 text-sm">
            {error}
          </p>
        ) : !doc ? (
          <p className="text-muted-foreground p-4 text-sm">{T.loading}</p>
        ) : (
          <div
            className="flex flex-col items-center gap-3 p-2"
            style={{ width: 'max-content', minWidth: '100%' }}
          >
            {sizes.map((s, i) => (
              <div
                key={i}
                data-page={i}
                className="shrink-0 rounded bg-white shadow"
                style={{ width: cssWidth, height: (cssWidth * s.h) / s.w }}
              >
                {visible.has(i) && <PageCanvas doc={doc} index={i} cssWidth={cssWidth} />}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

/** 1ページの canvas。外れたら描画を止め、canvas の領域も返す */
function PageCanvas({
  doc,
  index,
  cssWidth,
}: {
  doc: PDFDocumentProxy;
  index: number;
  cssWidth: number;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const canvas = ref.current;
    if (!canvas) return;
    let alive = true;
    let task: RenderTask | undefined;
    const dpr = Math.min(window.devicePixelRatio || 1, MAX_DPR);
    void doc
      .getPage(index + 1)
      .then((page) => {
        if (!alive) {
          page.cleanup();
          return;
        }
        const base = page.getViewport({ scale: 1 });
        const vp = page.getViewport({ scale: (cssWidth * dpr) / base.width });
        canvas.width = Math.floor(vp.width);
        canvas.height = Math.floor(vp.height);
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        task = page.render({ canvasContext: ctx, canvas, viewport: vp });
        return task.promise.then(() => page.cleanup());
      })
      .catch((e: unknown) => {
        // 描き直しで止めたときは、失敗ではない
        if (alive && nameOf(e) !== 'RenderingCancelledException') setFailed(true);
      });
    return () => {
      alive = false;
      task?.cancel();
      // 離れたページの領域を返す
      canvas.width = 0;
      canvas.height = 0;
    };
  }, [doc, index, cssWidth]);

  return (
    <>
      {failed && <p className="text-destructive p-2 text-sm">{T.pageFailed}</p>}
      <canvas
        ref={ref}
        role="img"
        aria-label={T.pageLabel(index + 1)}
        className="block size-full"
      />
    </>
  );
}

function nameOf(e: unknown): string {
  return typeof e === 'object' && e !== null && 'name' in e ? String(e.name) : '';
}

function errorText(e: unknown): string {
  return nameOf(e) === 'PasswordException' ? T.password : T.broken;
}
