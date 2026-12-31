import { TEXTS } from '@/lib/texts';
import { uploadAttachment } from '@/lib/attachmentUpload';
import type { FieldSpec } from '@/lib/forms/schema';
import {
  MAX_FILE_BYTES,
  fileRawHref,
  fileSampleHref,
  fileThumbnailHref,
  hasSample,
  submissionApi,
  templateHref,
  type AttachedFile,
} from '@/lib/submissions';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Input,
  StatusBadge,
  type StatusTone,
} from '@kosensai/ui';
import { Download, ExternalLink, Eye, Trash2 } from 'lucide-react';
import { useEffect, useState, type ChangeEvent } from 'react';
import { useForm } from './FormContext';

const T = TEXTS.formsFileField;

const STATUS: Record<AttachedFile['status'], { tone: StatusTone; label: string }> = {
  pending: { tone: 'progress', label: T.statusPending },
  scanning: { tone: 'progress', label: T.statusPending },
  clean: { tone: 'success', label: T.statusClean },
  rejected: { tone: 'danger', label: T.statusRejected },
};

/** ファイルを base64（データの部分だけ）にする */
export function toBase64(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => {
      const s = typeof r.result === 'string' ? r.result : '';
      resolve(s.slice(s.indexOf(',') + 1));
    };
    r.onerror = () => reject(r.error ?? new Error('read failed'));
    r.readAsDataURL(file);
  });
}

/** 添付（format: file-ref）。値は添付の id。送っている間・検査中・使えない を出し、検査は間隔を空けて取り直す */
export function FileField({
  spec,
  value,
  readOnly,
}: {
  spec: FieldSpec;
  value: unknown;
  readOnly: boolean;
}) {
  const ctx = useForm();
  const id = typeof value === 'string' ? value : undefined;
  const [file, setFile] = useState<AttachedFile | null>(null);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState('');
  const [sample, setSample] = useState(false);

  // 検査の状態を取り直す（検査中の間だけ。画面を離れたら止める）
  useEffect(() => {
    if (!id) {
      setFile(null);
      return;
    }
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = () =>
      submissionApi.file(id).then(
        (f) => {
          if (!alive) return;
          setFile(f);
          if (f.status === 'pending' || f.status === 'scanning')
            timer = setTimeout(() => void poll(), 3000);
        },
        () => alive && setError(T.attachmentStatusFailed),
      );
    void poll();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [id]);

  const onPick = async (e: ChangeEvent<HTMLInputElement>) => {
    const picked = e.target.files?.[0];
    e.target.value = '';
    if (!picked) return;
    if (picked.size > MAX_FILE_BYTES) {
      setError(TEXTS.formFields.fileTooLarge);
      return;
    }
    setError('');
    setUploading(true);
    try {
      // R2 が使えれば署名付き PUT で直接送る。使えなければ直接の送信（11-FR-50）
      const up = await uploadAttachment(picked, submissionApi, toBase64);
      setFile(up);
      ctx.setAt(spec.path, up.id);
    } catch {
      setError(TEXTS.formFields.uploadFailed);
    } finally {
      setUploading(false);
    }
  };

  const status = file ? STATUS[file.status] : undefined;
  return (
    <div className="space-y-3">
      {id ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm break-all">{file?.name ?? T.attachedFile}</span>
          {status && <StatusBadge tone={status.tone}>{status.label}</StatusBadge>}
          {file?.status === 'clean' && file.hasThumbnail && (
            <img
              src={fileThumbnailHref(id)}
              alt={T.thumbnailAlt(file.name)}
              className="h-16 w-16 rounded border object-cover"
            />
          )}
          {file?.status === 'clean' && (
            <Button asChild variant="ghost" size="sm" className="h-11 sm:h-8">
              <a href={fileRawHref(id)} target="_blank" rel="noopener">
                <ExternalLink aria-hidden />
                {TEXTS.common.open}
              </a>
            </Button>
          )}
          {file?.status === 'clean' && ctx.reviewing && hasSample(file.name) && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-11 sm:h-8"
              onClick={() => setSample(true)}
            >
              <Eye aria-hidden />
              {T.sampleButton}
            </Button>
          )}
          {!readOnly && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-11 sm:h-8"
              onClick={() => ctx.setAt(spec.path, undefined)}
            >
              <Trash2 aria-hidden />
              {TEXTS.common.remove}
            </Button>
          )}
        </div>
      ) : readOnly ? (
        <span className="text-muted-foreground text-sm">{T.noAttachment}</span>
      ) : null}
      {!readOnly && ctx.preview && (
        <p className="text-muted-foreground text-sm">{T.previewNoAttach}</p>
      )}
      {!readOnly && !ctx.preview && (
        <Input
          type="file"
          disabled={uploading}
          aria-label={TEXTS.formFields.fileOf(spec.title)}
          onChange={(e) => void onPick(e)}
          className="h-11 max-w-full text-sm sm:h-9"
        />
      )}
      {id && file && (
        <Dialog open={sample} onOpenChange={setSample}>
          <DialogContent className="flex h-[85vh] max-w-4xl flex-col gap-3 p-4">
            <DialogHeader>
              <DialogTitle className="break-all">{file.name}</DialogTitle>
              <DialogDescription>{T.samplePdfTitle}</DialogDescription>
            </DialogHeader>
            {sample && (
              <iframe
                src={fileSampleHref(id)}
                title={T.sampleTitle(file.name)}
                className="min-h-0 w-full flex-1 rounded border"
              />
            )}
          </DialogContent>
        </Dialog>
      )}
      {uploading && <p className="text-muted-foreground text-sm">{T.sending}</p>}
      {error && <p className="text-destructive text-sm">{error}</p>}
      {spec.templateFileId && (
        <Button asChild variant="outline" size="sm" className="h-11 sm:h-8">
          <a href={templateHref(ctx.formVersionId, spec.templateFileId)} download>
            <Download aria-hidden />
            {T.downloadTemplate}
          </a>
        </Button>
      )}
    </div>
  );
}
