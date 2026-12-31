import { TEXTS } from '@/lib/texts';
import { useState } from 'react';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Label,
  Radio,
  RadioGroup,
  Textarea,
} from '@kosensai/ui';
import type { ReviseResult } from '@/lib/documentsAdmin';
import { ErrorAlert } from '@/components/Page';

const T = TEXTS.adminformDialogs;

/** 控えの保存時刻を、画面の短い文にする */
export const savedAtLabel = (iso: string): string => {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString('ja-JP', {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
};

/**
 * 保存していない編集が残っているときの確認。どちらを選んでも、画面の入力は決まる前に控えを消さない。
 * 「続きから」は控えを使い、「新しく作成」（既存は「保存済みの内容から」）は控えを消す。
 */
export function DraftDialog({
  savedAt,
  serverChanged,
  existing,
  onContinue,
  onFresh,
}: {
  savedAt: string;
  /** 控えを作った後に、サーバーの状態が変わっている */
  serverChanged: boolean;
  existing: boolean;
  onContinue: () => void;
  onFresh: () => void;
}) {
  return (
    <AlertDialog open>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{TEXTS.adminForm.editingWarning}</AlertDialogTitle>
          <AlertDialogDescription render={<div />}>
            <p>{T.restoreDraftPrompt(savedAtLabel(savedAt))}</p>
            {serverChanged && <p className="mt-2">{T.newerSaveExists}</p>}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <Button variant="outline" className="h-11" onClick={onFresh}>
            {existing ? T.restoreFromSaved : TEXTS.adminForm.createNew}
          </Button>
          <Button className="h-11" onClick={onContinue}>
            {TEXTS.adminForm.resume}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/**
 * 公開後の更新の確認。dryRun の結果（追加・削除の項目）を見せ、通知するかを選ぶ。
 * 通知は既定で「通知しない」。通知するときだけ、本文（任意・500字まで）を入れられる。
 */
export function ReviseDialog({
  preview,
  error,
  pending,
  onClose,
  onConfirm,
}: {
  preview: ReviseResult;
  error: string;
  pending: boolean;
  onClose: () => void;
  onConfirm: (notify: boolean, message: string) => void;
}) {
  const [notify, setNotify] = useState<'no' | 'yes'>('no');
  const [message, setMessage] = useState('');
  const none = preview.added.length === 0 && preview.removed.length === 0;
  return (
    <AlertDialog open onOpenChange={(o) => !o && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{T.updatePublishedTitle}</AlertDialogTitle>
          <AlertDialogDescription render={<div />}>
            <div className="space-y-3">
              {none && <p>{T.noItemChanges}</p>}
              {preview.added.length > 0 && (
                <div>
                  <p className="font-medium">{TEXTS.adminForm.addedCount(preview.added.length)}</p>
                  <ul className="list-disc pl-5 text-sm">
                    {preview.added.map((a) => (
                      <li key={a.key}>{a.title || a.key}</li>
                    ))}
                  </ul>
                </div>
              )}
              {preview.removed.length > 0 && (
                <div>
                  <p className="font-medium">{T.deleteCount(preview.removed.length)}</p>
                  <ul className="list-disc pl-5 text-sm">
                    {preview.removed.map((r) => (
                      <li key={r.key}>
                        {TEXTS.adminForm.answerCounts(r.title || r.key, r.answers, r.drafts)}
                      </li>
                    ))}
                  </ul>
                  <p className="mt-2 text-sm">{TEXTS.adminForm.removedItems}</p>
                </div>
              )}
            </div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="grid gap-3">
          <RadioGroup
            aria-label={T.notifyTargetsTitle}
            className="gap-1"
            value={notify}
            onValueChange={(v) => setNotify(v === 'yes' ? 'yes' : 'no')}
          >
            <Label className="flex min-h-11 items-center gap-2 font-normal">
              <Radio value="no" />
              {T.notifyNone}
            </Label>
            <Label className="flex min-h-11 items-center gap-2 font-normal">
              <Radio value="yes" />
              {T.notifyInbox}
            </Label>
          </RadioGroup>
          {notify === 'yes' && (
            <div className="grid gap-1.5">
              <Label htmlFor="revise-message">{T.notifyMessage}</Label>
              <Textarea
                id="revise-message"
                rows={3}
                maxLength={500}
                value={message}
                onChange={(e) => setMessage(e.target.value)}
              />
            </div>
          )}
          {error && <ErrorAlert>{error}</ErrorAlert>}
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel onClick={onClose}>{T.cancel}</AlertDialogCancel>
          <Button
            className="h-11"
            disabled={pending}
            onClick={() => onConfirm(notify === 'yes', notify === 'yes' ? message.trim() : '')}
          >
            {TEXTS.common.update}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
