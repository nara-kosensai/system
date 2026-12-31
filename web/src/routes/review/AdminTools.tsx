import { useState } from 'react';
import { Button, Textarea, toast } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Notice, Section } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { mdhm } from '@/lib/datetime';
import { reasonError, reviewApi } from '@/lib/reviewScreen';
import type { ReviewContext } from '@/lib/reviews';
import type { Submission } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.reviewAdminTools;

/** 審査の画面の管理者の操作（SPEC-11 11-FR-25・61）。管理者にだけ出す（サーバーも同じ判定をする） */
export function ReviewAdminTools({
  submission,
  ctx,
  isAdmin,
  onChanged,
}: {
  submission: Submission;
  ctx: ReviewContext;
  isAdmin: boolean;
  /** 取り消し・見たあとに、画面の中身を取り直す */
  onChanged: () => Promise<unknown>;
}) {
  if (!isAdmin) return null;
  const showRevoke = submission.status === 'approved' || ctx.revokeRequest != null;
  if (!showRevoke) return null;
  return (
    <Section title={T.adminOperationsTitle}>
      <div className="space-y-6">
        <RevokeBlock
          submissionId={submission.id}
          status={submission.status}
          request={ctx.revokeRequest ?? null}
          onChanged={onChanged}
        />
      </div>
    </Section>
  );
}

/** 承認の取り消し。一人目が依頼し、別の管理者が承認すると差し戻しになる（11-FR-25） */
function RevokeBlock({
  submissionId,
  status,
  request,
  onChanged,
}: {
  submissionId: string;
  status: string;
  request: ReviewContext['revokeRequest'] | null;
  onChanged: () => Promise<unknown>;
}) {
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState('');
  const [err, setErr] = useState('');

  if (status !== 'approved' && !request) return null;

  const fail = (e: unknown) => {
    if (e instanceof ProblemError && e.problem === 'revoke-needs-second-approver') {
      setErr(T.requesterCannotApprove);
    } else {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  const request_ = async () => {
    const e = reasonError(reason);
    if (e) {
      setErr(e);
      return;
    }
    setErr('');
    const ok = await confirm({
      title: T.revokeRequestConfirmTitle,
      description: T.revokeRequestDescription,
      confirmLabel: T.requestConfirmLabel,
    });
    if (!ok) return;
    setBusy(true);
    try {
      const out = await reviewApi.revokeApproval(submissionId, reason.trim());
      toast.success(out.kind === 'pending' ? T.revokeRequestedToast : T.revokeCancelledToast);
      await onChanged();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const approve = async () => {
    const ok = await confirm({
      title: T.cancelRevokeConfirmTitle,
      description: T.cancelRevokeConfirmDescription,
      confirmLabel: T.cancelRevokeConfirmLabel,
    });
    if (!ok) return;
    setErr('');
    setBusy(true);
    try {
      await reviewApi.revokeApproval(submissionId);
      toast.success(T.revokeCancelledToast);
      await onChanged();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-3">
      <h3 className="font-medium">{TEXTS.review.revokeApproval}</h3>
      {request ? (
        <Notice kind="warning" title={T.revokeRequestBlockTitle}>
          <p className="break-words whitespace-pre-wrap">{request.reason}</p>
          <p className="text-muted-foreground mt-1 text-xs">
            {T.revokeRequestedAt(mdhm(request.at))}
          </p>
          <p className="mt-2">{T.revokeApproverNote}</p>
        </Notice>
      ) : (
        <p className="text-muted-foreground text-sm">{T.revokeRequestHelp}</p>
      )}
      {err && <ErrorAlert>{err}</ErrorAlert>}
      {request ? (
        <Button
          variant="destructive"
          className="h-11"
          disabled={busy}
          onClick={() => void approve()}
        >
          {TEXTS.review.approveAndRevoke}
        </Button>
      ) : (
        <div className="grid gap-3">
          <label htmlFor="rv-reason" className="text-sm font-medium">
            {T.revokeReasonRequired}
          </label>
          <Textarea
            id="rv-reason"
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            aria-invalid={err !== ''}
          />
          <Button
            variant="outline"
            className="h-11 w-full sm:w-auto"
            disabled={busy}
            onClick={() => void request_()}
          >
            {TEXTS.review.requestRevoke}
          </Button>
        </div>
      )}
    </div>
  );
}
