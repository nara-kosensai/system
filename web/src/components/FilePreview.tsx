import { useEffect, useState } from 'react';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@kosensai/ui';
import { Download, Eye, Trash2 } from 'lucide-react';
import { PdfView } from '@/components/PdfView';
import type { NoticeAttachment } from '@/lib/inbox';
import { ProblemError } from '@/lib/auth';
import { fileRawHref, submissionApi } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.filePreview;
/** 見本の準備を待つ間隔と、諦めるまでの時間 */
const PREPARE_POLL_MS = 3000;
const PREPARE_GIVE_UP_MS = 60_000;

const IMAGE_MIME: Record<string, string> = {
  png: 'image/png',
  jpeg: 'image/jpeg',
  webp: 'image/webp',
  heic: 'image/heic',
};

/** 大きさの表示（KB・MB） */
export function sizeText(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)}MB`;
  return `${Math.max(1, Math.round(bytes / 1024))}KB`;
}

function base64ToBytes(b64: string): Uint8Array<ArrayBuffer> {
  const bin = atob(b64);
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/** 添付の一覧。見る（画面の中で開く）・ダウンロード・（onRemove があれば）外す */
export function AttachmentList({
  attachments,
  onRemove,
}: {
  attachments: NoticeAttachment[];
  onRemove?: (id: string) => void;
}) {
  const [viewing, setViewing] = useState<NoticeAttachment | null>(null);
  return (
    <>
      <ul className="divide-y rounded-md border">
        {attachments.map((a) => (
          <li key={a.id} className="flex flex-wrap items-center gap-2 px-3 py-1">
            <span className="min-w-0 basis-full pt-1 text-sm break-all sm:flex-1 sm:basis-0 sm:pt-0">
              {a.name}
            </span>
            <span className="text-muted-foreground mr-auto text-xs sm:mr-0">
              {sizeText(a.size)}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-11 sm:h-8"
              onClick={() => setViewing(a)}
            >
              <Eye aria-hidden />
              {T.view}
            </Button>
            <Button asChild variant="outline" size="sm" className="h-11 sm:h-8">
              <a href={fileRawHref(a.id)} download={a.name}>
                <Download aria-hidden />
                {T.download}
              </a>
            </Button>
            {onRemove && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-11 sm:h-8"
                onClick={() => onRemove(a.id)}
              >
                <Trash2 aria-hidden />
                {T.remove}
              </Button>
            )}
          </li>
        ))}
      </ul>
      {viewing && <FilePreviewDialog file={viewing} onClose={() => setViewing(null)} />}
    </>
  );
}

type View =
  | { s: 'loading' }
  | { s: 'preparing' }
  | { s: 'image'; url: string; broken: boolean }
  | { s: 'pdf'; data: Uint8Array }
  | { s: 'error'; message: string; retry: boolean };

/**
 * 添付の中身を、ダウンロードせずに画面の中で見る。画像は img、PDF は PdfView。
 * docx・xlsx は PDF の見本を見る（準備中なら取り直す）。閉じたら止める。
 */
export function FilePreviewDialog({
  file,
  onClose,
}: {
  file: NoticeAttachment;
  onClose: () => void;
}) {
  const [view, setView] = useState<View>({ s: 'loading' });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const id = file.id;
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let url: string | undefined;
    const started = Date.now();
    const show = (v: View) => {
      if (alive) setView(v);
    };
    const fail = (message: string, retry = true) => show({ s: 'error', message, retry });

    // docx・xlsx の見本。準備中なら間隔を空けて取り直し、1分で諦める
    const loadPreview = async (): Promise<void> => {
      try {
        const r = await submissionApi.content(id, 'preview');
        show({ s: 'pdf', data: base64ToBytes(r.contentBase64) });
      } catch (e) {
        if (!alive) return;
        if (!(e instanceof ProblemError && e.status === 404)) return fail(T.loadFailed);
        const f = await submissionApi.file(id).catch(() => undefined);
        if (!alive) return;
        if (f?.previewStatus === 'queued') {
          if (Date.now() - started > PREPARE_GIVE_UP_MS) return fail(T.prepareSlow);
          show({ s: 'preparing' });
          timer = setTimeout(() => void loadPreview(), PREPARE_POLL_MS);
          return;
        }
        fail(T.noPreview, false);
      }
    };

    const load = async () => {
      try {
        if (file.kind in IMAGE_MIME) {
          const r = await submissionApi.content(id, 'file');
          if (!alive) return;
          url = URL.createObjectURL(
            new Blob([base64ToBytes(r.contentBase64)], { type: IMAGE_MIME[file.kind] }),
          );
          show({ s: 'image', url, broken: false });
        } else if (file.kind === 'pdf') {
          const r = await submissionApi.content(id, 'file');
          show({ s: 'pdf', data: base64ToBytes(r.contentBase64) });
        } else {
          await loadPreview();
        }
      } catch {
        fail(T.loadFailed);
      }
    };

    setView({ s: 'loading' });
    void load();
    return () => {
      alive = false;
      clearTimeout(timer);
      // 画像の URL は必ず片づける
      if (url) URL.revokeObjectURL(url);
    };
  }, [file.id, file.kind, attempt]);

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="flex h-[92dvh] w-[calc(100vw-1rem)] max-w-5xl flex-col gap-3 p-3 sm:p-4">
        <DialogHeader>
          <DialogTitle className="break-all">{file.name}</DialogTitle>
          <DialogDescription>{sizeText(file.size)}</DialogDescription>
        </DialogHeader>
        <div>
          <Button asChild variant="outline" size="sm" className="h-11 sm:h-8">
            <a href={fileRawHref(file.id)} download={file.name}>
              <Download aria-hidden />
              {T.download}
            </a>
          </Button>
        </div>
        <div className="flex min-h-0 flex-1 flex-col overflow-auto">
          <ViewBody
            view={view}
            file={file}
            onRetry={() => setAttempt((n) => n + 1)}
            onBroken={() => setView((v) => (v.s === 'image' ? { ...v, broken: true } : v))}
          />
        </div>
      </DialogContent>
    </Dialog>
  );
}

function ViewBody({
  view,
  file,
  onRetry,
  onBroken,
}: {
  view: View;
  file: NoticeAttachment;
  onRetry: () => void;
  /** 画像が出せなかった（HEIC は Safari 以外で出せない） */
  onBroken: () => void;
}) {
  switch (view.s) {
    case 'loading':
      return <p className="text-muted-foreground text-sm">{T.loading}</p>;
    case 'preparing':
      return <p className="text-muted-foreground text-sm">{T.preparing}</p>;
    case 'image':
      return view.broken ? (
        <p role="alert" className="text-sm">
          {T.heicUnsupported}
        </p>
      ) : (
        <img
          src={view.url}
          alt={file.name}
          className="mx-auto max-h-full max-w-full object-contain"
          onError={onBroken}
        />
      );
    case 'pdf':
      return <PdfView data={view.data} title={file.name} />;
    case 'error':
      return (
        <div className="space-y-2">
          <p role="alert" className="text-destructive text-sm">
            {view.message}
          </p>
          {view.retry && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-11 sm:h-8"
              onClick={onRetry}
            >
              {T.retry}
            </Button>
          )}
        </div>
      );
  }
}
