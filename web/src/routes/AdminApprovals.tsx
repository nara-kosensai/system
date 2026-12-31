import { TEXTS } from '@/lib/texts';
import { useLoaderData, useRevalidator } from 'react-router';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import {
  approvalApi,
  dualLabel,
  type DualRequest,
  type RetentionExtension,
} from '@/lib/adminPeople';
import { mdhm } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';

const T = TEXTS.adminApprovals;

export type AdminApprovalsData = {
  dual: DualRequest[];
  retention: RetentionExtension[];
  /** いまの人の id（申請した本人は承認できないので、ボタンを出さない） */
  meId: string | null;
};

/** 人の表示。名前とメールを出す（同姓同名を見分けるため）。古い申請で名前がなければ id の先頭を出す */
const personLabel = (name?: string, email?: string, id?: string) => {
  if (name) return email ? `${name}（${email}）` : name;
  return id ? T.oldRequestNumber(id.slice(0, 8)) : '-';
};

const STATUS: Record<string, string> = {
  pending: T.statusPending,
  approved: T.statusApproved,
  rejected: TEXTS.common.reject,
  expired: T.statusExpired,
};

/**
 * 承認待ち（管理 > 承認待ち）。二者承認（非常時の CSV など）と、保存期限の延長を、別の管理者が承認・却下する。
 * 申請した本人は承認できない（サーバーでも確かめる）。人の統合は一人で行えるので、残っている申請は本人も承認できる。
 */
export function AdminApprovals() {
  const { dual, retention, meId } = useLoaderData<AdminApprovalsData>();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();

  const pendingDual = dual.filter((d) => d.status === 'pending');
  const pendingRetention = retention.filter((r) => r.status === 'pending');
  const isMine = (requestedBy: string) => meId !== null && requestedBy === meId;

  async function decide(
    title: string,
    description: string,
    confirmLabel: string,
    act: () => Promise<void>,
    success: string,
  ) {
    const ok = await confirm({ title, description, confirmLabel });
    if (!ok) return;
    await run(act, {
      success,
      onSuccess: () => void revalidate(),
    });
  }

  return (
    <Page wide>
      <PageHeader title={T.statusPending} note={T.approvalNote} />

      {error && <ErrorAlert>{error}</ErrorAlert>}

      <section className="space-y-3">
        <h2 className="text-base font-medium">{T.dualApproval}</h2>
        {pendingDual.length === 0 && <Empty>{T.noPendingApprovals}</Empty>}
        {pendingDual.map((d) => (
          <Card key={d.id}>
            <CardHeader>
              <CardTitle className="flex flex-wrap items-center gap-2 text-base">
                {dualLabel(d.action)}
                <Badge variant="secondary">{STATUS[d.status]}</Badge>
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <p className="text-sm">{T.requestedAt(mdhm(d.requestedAt))}</p>
              {d.action === 'people.merge' && (
                <div className="space-y-1 text-sm">
                  <p>{T.keepPerson(personLabel(d.keepName, d.keepEmail, d.keep))}</p>
                  <p>{T.deletePerson(personLabel(d.dropName, d.dropEmail, d.drop))}</p>
                </div>
              )}
              {d.note && <p className="text-sm whitespace-pre-wrap">{T.reasonLabel(d.note)}</p>}
              {d.action !== 'people.merge' && isMine(d.requestedBy) ? (
                <p className="text-muted-foreground text-sm">{TEXTS.approvals.ownRequest}</p>
              ) : (
                <div className="flex gap-2">
                  <Button
                    className="h-11 flex-1 sm:h-9 sm:flex-none"
                    disabled={pending}
                    onClick={() =>
                      void decide(
                        T.approveDualConfirm(dualLabel(d.action)),
                        T.approveDualNote,
                        TEXTS.common.approve,
                        () => approvalApi.approveDual(d.id),
                        T.approvedToast,
                      )
                    }
                  >
                    {TEXTS.common.approve}
                  </Button>
                  <Button
                    variant="outline"
                    className="h-11 flex-1 sm:h-9 sm:flex-none"
                    disabled={pending}
                    onClick={() =>
                      void decide(
                        T.rejectConfirm,
                        T.rejectNote,
                        TEXTS.common.reject,
                        () => approvalApi.rejectDual(d.id),
                        T.rejectedToast,
                      )
                    }
                  >
                    {TEXTS.common.reject}
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>
        ))}
      </section>

      <section className="space-y-3">
        <h2 className="text-base font-medium">{T.retentionExtension}</h2>
        {pendingRetention.length === 0 && <Empty>{T.noPendingApprovals}</Empty>}
        {pendingRetention.map((r) => (
          <Card key={r.id}>
            <CardHeader>
              <CardTitle className="flex flex-wrap items-center gap-2 text-base">
                {r.until.split('-').map(Number).join('/')} {T.extendUntilSuffix}
                <Badge variant="secondary">{STATUS[r.status]}</Badge>
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <p className="text-sm">{T.requestedAt(mdhm(r.requestedAt))}</p>
              <p className="text-sm whitespace-pre-wrap">{T.retentionReason(r.reason)}</p>
              {isMine(r.requestedBy) ? (
                <p className="text-muted-foreground text-sm">{TEXTS.approvals.ownRequest}</p>
              ) : (
                <div className="flex gap-2">
                  <Button
                    className="h-11 flex-1 sm:h-9 sm:flex-none"
                    disabled={pending}
                    onClick={() =>
                      void decide(
                        T.extendRetentionConfirm,
                        T.approveRetentionNote,
                        TEXTS.common.approve,
                        () => approvalApi.approveRetention(r.id),
                        T.approvedToast,
                      )
                    }
                  >
                    {TEXTS.common.approve}
                  </Button>
                  <Button
                    variant="outline"
                    className="h-11 flex-1 sm:h-9 sm:flex-none"
                    disabled={pending}
                    onClick={() =>
                      void decide(
                        T.rejectConfirm,
                        T.rejectRetentionNote,
                        TEXTS.common.reject,
                        () => approvalApi.rejectRetention(r.id),
                        T.rejectedToast,
                      )
                    }
                  >
                    {TEXTS.common.reject}
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>
        ))}
      </section>
    </Page>
  );
}
