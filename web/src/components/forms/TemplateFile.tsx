import { TEXTS } from '@/lib/texts';
import { useEffect, useRef, useState } from 'react';
import { Button, Input, Label, StatusBadge } from '@kosensai/ui';
import { Download, Trash2 } from 'lucide-react';
import { toBase64 } from '@/components/forms/FileField';
import { formApi, templateHref } from '@/lib/documentsAdmin';
import { MAX_FILE_BYTES, type AttachedFile } from '@/lib/submissions';

const T = TEXTS.formsTemplateFile;

/**
 * ファイルの項目に付ける雛形（SPEC-11 11-FR-01・06）。団体はダウンロードして記入し、添付で出す。
 * 上げたファイルは、検査を通ってから項目に付く。
 */
export function TemplateFile({
  id,
  fileId,
  formVersionId,
  onChange,
}: {
  id: string;
  fileId: string;
  formVersionId: string;
  onChange: (fileId: string) => void;
}) {
  const [uploaded, setUploaded] = useState<AttachedFile | null>(null);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState('');
  // 開いたときから付いていた雛形だけ、この版からダウンロードできる（新しい雛形は保存するまで版に入らない）
  const [savedId] = useState(fileId);

  // 送信や検査を待つ間に直した内容を消さないよう、いつも最新の onChange を呼ぶ
  const latest = useRef(onChange);
  useEffect(() => {
    latest.current = onChange;
  }, [onChange]);

  // 検査の状態を取り直す（検査中の間だけ。画面を離れたら止める）
  useEffect(() => {
    if (!uploaded || uploaded.status === 'clean' || uploaded.status === 'rejected') return;
    let alive = true;
    const t = setTimeout(() => {
      formApi.file(uploaded.id).then(
        (f) => {
          if (!alive) return;
          setUploaded(f);
          if (f.status === 'clean') latest.current(f.id);
        },
        () => alive && setError(T.inspectionStatusFailed),
      );
    }, 3000);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [uploaded]);

  const onPick = async (file: File | undefined) => {
    if (!file) return;
    if (file.size > MAX_FILE_BYTES) {
      setError(T.fileSizeLimit);
      return;
    }
    setError('');
    setUploading(true);
    try {
      const f = await formApi.uploadTemplate({
        name: file.name.slice(0, 200),
        contentBase64: await toBase64(file),
      });
      setUploaded(f);
      if (f.status === 'clean') latest.current(f.id);
    } catch {
      setError(TEXTS.formFields.uploadFailed);
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{T.templateLabel}</Label>
      {fileId ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm break-all">{uploaded?.name ?? T.templateAvailable}</span>
          {fileId === savedId && formVersionId && (
            <Button asChild variant="ghost" size="sm" className="h-11 sm:h-8">
              <a href={templateHref(formVersionId, fileId)} download>
                <Download aria-hidden />
                {T.downloadButton}
              </a>
            </Button>
          )}
          <Button
            variant="ghost"
            size="sm"
            className="h-11 sm:h-8"
            onClick={() => {
              setUploaded(null);
              onChange('');
            }}
          >
            <Trash2 aria-hidden />
            {TEXTS.common.remove}
          </Button>
        </div>
      ) : (
        <Input
          id={id}
          type="file"
          disabled={uploading}
          onChange={(e) => {
            void onPick(e.target.files?.[0]);
            e.target.value = '';
          }}
          className="h-11 max-w-full text-sm sm:h-9"
        />
      )}
      {uploading && <p className="text-muted-foreground text-sm">{T.uploading}</p>}
      {!fileId && uploaded && uploaded.status !== 'clean' && (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="break-all">{uploaded.name}</span>
          {uploaded.status === 'rejected' ? (
            <StatusBadge tone="danger">{T.fileUnusable}</StatusBadge>
          ) : (
            <StatusBadge tone="progress">{T.inspecting}</StatusBadge>
          )}
        </div>
      )}
      {error && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
    </div>
  );
}
