import { PersonAvatar } from '@/components/PersonAvatar';
import { useState, type ReactNode } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';
import { Empty, ErrorAlert, Page, PageHeader, Section } from '@/components/Page';
import { useConfirm } from '@/components/ConfirmDialog';
import { MemberSearch } from '@/components/MemberSearch';
import { ParticipationInvites } from '@/components/ParticipationInvites';
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { ProblemError } from '@/lib/auth';
import { mdhm } from '@/lib/datetime';
import type { InviteLink } from '@/lib/inviteApi';
import { TEXTS } from '@/lib/texts';
import {
  myParticipationApi,
  memberApi,
  roleLabel,
  rolesFor,
  ruleMessage,
  type MembershipRequest,
  type OrgHead,
  type ParticipationMember,
  type Role,
} from '@/lib/orgs';

const T = TEXTS.orgsMembers;

export type OrgMembersData = {
  head: OrgHead;
  /** 名簿（代表者・担当教員・管理者だけ。読めなければ null） */
  members: ParticipationMember[] | null;
  /** 参加の申請（代表者と管理者だけ） */
  requests: MembershipRequest[];
  /** この参加の使える招待コード（代表者と管理者だけ） */
  invites: InviteLink[];
  isAdmin: boolean;
};

const LIST = 'bg-card divide-y rounded-lg border';

/** 操作の失敗を、その行の近くに出す文言にする（409 は決まりの名前から日本語にする） */
const failure = (e: unknown): string => {
  if (e instanceof ProblemError && e.status === 409) return ruleMessage(e.rule);
  return e instanceof Error ? e.message : T.genericFailed;
};

/** 団体の構成員。代表者・担当教員・管理者は全員の一覧と管理、一般の構成員は自分の役割と「抜ける」だけ */
export function OrgMembers() {
  const { head, members, requests, invites, isAdmin } = useLoaderData<OrgMembersData>();
  const navigate = useNavigate();
  /** 追加のメニューから開く画面（参加コード・前の年度からの選択） */
  const [dialog, setDialog] = useState<'code' | 'search' | null>(null);
  const revalidator = useRevalidator();
  const confirm = useConfirm();
  const [busy, setBusy] = useState<string | null>(null);
  const [rowErrors, setRowErrors] = useState<Record<string, string>>({});
  const [requestRoles, setRequestRoles] = useState<Record<string, Role>>({});
  const [deleteError, setDeleteError] = useState('');

  const isRep = isAdmin || head.memberships.some((m) => m.role === 'representative');
  const canManage = isAdmin || head.memberships.some((m) => m.role === 'representative');
  const mineIds = new Set(head.memberships.map((m) => m.id));
  // 代表者を変える・外す・抜けるのと、代表者にするのは管理者だけ（10-FR-53。サーバーでも確かめる）
  // 参加の種類で使える役職だけを出す（10-FR-81）
  const kindRoles = rolesFor(head.kind);
  const roleOptions = isAdmin ? kindRoles : kindRoles.filter((r) => r !== 'representative');
  // 団体を消せるのは、自分が代表者のときだけ（管理者でも代表者でなければ不可。10-FR-79）
  const isMyRepresentative = head.memberships.some((m) => m.role === 'representative');
  // ほかの構成員がいれば消せない。名簿が取れなければ、確かめられないので消せない側に倒す
  const hasOthers = members?.some((m) => !mineIds.has(m.membershipId)) ?? false;
  const deleteBlocked = members === null || hasOthers;

  /** 操作を1つずつ走らせ、失敗はキーの行に出す。成功したら画面の情報を取り直す */
  const act = async (
    key: string,
    fn: () => Promise<unknown>,
    success: string,
    { reload = true }: { reload?: boolean } = {},
  ) => {
    setBusy(key);
    setRowErrors((cur) => ({ ...cur, [key]: '' }));
    try {
      await fn();
      toast.success(success);
      if (reload) void revalidator.revalidate();
      return true;
    } catch (e) {
      setRowErrors((cur) => ({ ...cur, [key]: failure(e) }));
      return false;
    } finally {
      setBusy(null);
    }
  };

  const leave = async (membershipId: string) => {
    const ok = await confirm({
      title: T.leaveOrgTitle,
      description: T.leaveOrgDesc,
      confirmLabel: T.leaveOrgConfirm,
      destructive: true,
    });
    if (!ok) return;
    // 抜けたあとは、この参加の画面を開けない。取り直さずに一覧へ移る
    const done = await act(
      membershipId,
      () => memberApi.leave(head.id, membershipId),
      T.leftOrgDone,
      { reload: false },
    );
    if (done) void navigate('/orgs', { replace: true });
  };

  const removeMember = async (m: ParticipationMember) => {
    const ok = await confirm({
      title: T.removeMemberTitle,
      description: T.removeMemberDesc(m.displayName, roleLabel(m.role)),
      confirmLabel: TEXTS.common.remove,
      destructive: true,
    });
    if (!ok) return;
    await act(m.membershipId, () => memberApi.remove(head.id, m.membershipId), T.removedToast);
  };

  const changeRole = (m: ParticipationMember, role: Role) => {
    if (role === m.role) return;
    void act(
      m.membershipId,
      () => memberApi.changeRole(head.id, m.membershipId, role),
      T.roleChangedToast,
    );
  };

  const approve = (r: MembershipRequest) => {
    const role = requestRoles[r.id] ?? 'member';
    void act(
      `request:${r.id}`,
      () => memberApi.approve(head.id, r.id, role),
      T.approvedToast(r.displayName),
    );
  };

  const reject = async (r: MembershipRequest) => {
    const ok = await confirm({
      title: T.rejectTitle,
      description: T.rejectDesc(r.displayName),
      confirmLabel: T.rejectConfirm,
      destructive: true,
    });
    if (!ok) return;
    await act(`request:${r.id}`, () => memberApi.rejectRequest(head.id, r.id), T.rejectedToast);
  };

  /** 団体を消す（代表者。構成員がいないときだけ）。消したら、自分の画面がなくなるので、ホームへ移る */
  const deleteGroup = async () => {
    const ok = await confirm({
      title: TEXTS.orgDelete.confirmTitle,
      description: TEXTS.orgDelete.confirmDescription,
      confirmLabel: TEXTS.orgDelete.confirmLabel,
      destructive: true,
    });
    if (!ok) return;
    setBusy('delete');
    setDeleteError('');
    try {
      await myParticipationApi.remove(head.id);
      toast.success(TEXTS.orgDelete.done);
      void navigate('/', { replace: true });
    } catch (e) {
      setDeleteError(failure(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <Page width="mid">
      <PageHeader
        title={T.membersTitle}
        badges={<Badge variant="outline">{head.name}</Badge>}
        back={{ to: `/orgs/${head.id}`, label: T.overviewBackLabel }}
        refresh
        actions={
          canManage && isRep ? (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={<Button className="h-11 sm:h-9" />}
              >
                {TEXTS.orgMembers.addMemberButton}
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onClick={() => setDialog('code')}>
                  {TEXTS.orgMembers.addByCodeItem}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => setDialog('search')}>
                  {TEXTS.orgMembers.addFromPrevItem}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => void navigate(`/orgs/${head.id}#org-roster-import`)}>
                  {TEXTS.orgMembers.addCsvItem}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          ) : undefined
        }
      />

      {head.mine && (
        <Section id="org-mine" title={T.yourAffiliationTitle}>
          <ul className={LIST}>
            {head.memberships.length === 0 && (
              <li className="text-muted-foreground px-3 py-3 text-sm">{T.advisorNoAffiliation}</li>
            )}
            {head.memberships.map((m) => (
              <li key={m.id} className="px-3 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="min-w-0 flex-1 text-sm font-medium">{roleLabel(m.role)}</span>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busy !== null || (m.role === 'representative' && !isAdmin)}
                    onClick={() => void leave(m.id)}
                  >
                    {T.leaveOrgConfirm}
                  </Button>
                </div>
                {m.role === 'representative' && !isAdmin && (
                  <p className="text-muted-foreground mt-1 text-sm">
                    {TEXTS.orgMembers.soleRepresentative}
                  </p>
                )}
                {rowErrors[m.id] && <RowError>{rowErrors[m.id]}</RowError>}
              </li>
            ))}
          </ul>
        </Section>
      )}

      {members && (
        <Section id="org-members" title={T.membersTitle} aside={T.countPeople(members.length)}>
          {members.length === 0 ? (
            <Empty>{T.noMembers}</Empty>
          ) : (
            <ul className={LIST}>
              {members.map((m) => {
                const self = mineIds.has(m.membershipId);
                const editable = canManage && !self && (isAdmin || m.role !== 'representative');
                return (
                  <li key={m.membershipId} className="px-3 py-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <PersonAvatar personId={m.personId} name={m.displayName} />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-sm font-medium">{m.displayName}</span>
                        <span className="text-muted-foreground block truncate text-xs break-all">
                          {m.email}
                        </span>
                      </span>
                      {editable ? (
                        <Select
                          value={m.role}
                          onValueChange={(v) => v && changeRole(m, v)}
                          disabled={busy !== null}
                        >
                          <SelectTrigger
                            className="h-11 w-full sm:w-40 sm:h-9"
                            aria-label={T.memberRoleAria(m.displayName)}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {roleOptions.map((r) => (
                              <SelectItem key={r} value={r}>
                                {roleLabel(r)}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      ) : (
                        <Badge variant="outline">{roleLabel(m.role)}</Badge>
                      )}
                      {editable && (
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busy !== null}
                          onClick={() => void removeMember(m)}
                        >
                          {TEXTS.common.remove}
                        </Button>
                      )}
                    </div>
                    {rowErrors[m.membershipId] && <RowError>{rowErrors[m.membershipId]}</RowError>}
                  </li>
                );
              })}
            </ul>
          )}
        </Section>
      )}

      {canManage && isRep && (
        <Dialog open={dialog !== null} onOpenChange={(o) => !o && setDialog(null)}>
          <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>
                {dialog === 'code' ? TEXTS.orgMembers.addByCodeItem : TEXTS.orgMembers.addFromPrevItem}
              </DialogTitle>
            </DialogHeader>
            {dialog === 'code' && (
              <ParticipationInvites
                key={`invites-${head.id}`}
                participationId={head.id}
                initial={invites}
                roles={roleOptions}
              />
            )}
            {dialog === 'search' && (
              <MemberSearch
                key={`search-${head.id}`}
                participationId={head.id}
                roles={roleOptions}
                onAdded={() => void revalidator.revalidate()}
              />
            )}
          </DialogContent>
        </Dialog>
      )}

      {/* 廃止した参加コードで届いた申請。残っている間だけ出す */}
      {canManage && isRep && requests.length > 0 && (
        <Section
          id="org-requests"
          title={T.joinRequestsTitle}
          aside={T.countRequests(requests.length)}
        >
          <ul className={LIST}>
            {requests.map((r) => (
              <li key={r.id} className="px-3 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <PersonAvatar personId={r.personId} name={r.displayName} />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{r.displayName}</span>
                    <span className="text-muted-foreground block truncate text-xs">
                      {T.requestEmailAt(r.email, mdhm(r.requestedAt))}
                    </span>
                  </span>
                  <Select
                    value={requestRoles[r.id] ?? 'member'}
                    onValueChange={(v) => v && setRequestRoles((cur) => ({ ...cur, [r.id]: v }))}
                    disabled={busy !== null}
                  >
                    <SelectTrigger
                      className="h-11 w-full sm:w-40 sm:h-9"
                      aria-label={T.memberRoleAria(r.displayName)}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {roleOptions.map((role) => (
                        <SelectItem key={role} value={role}>
                          {roleLabel(role)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Button size="sm" disabled={busy !== null} onClick={() => approve(r)}>
                    {TEXTS.common.approve}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busy !== null}
                    onClick={() => void reject(r)}
                  >
                    {TEXTS.common.reject}
                  </Button>
                </div>
                {rowErrors[`request:${r.id}`] && (
                  <RowError>{rowErrors[`request:${r.id}`]}</RowError>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      {isMyRepresentative && (
        <Section id="org-delete" title={TEXTS.orgDelete.title}>
          <div className="grid gap-2">
            {hasOthers && (
              <p className="text-muted-foreground text-sm">{TEXTS.orgDelete.othersRemain}</p>
            )}
            <div>
              <Button
                variant="destructive"
                disabled={busy !== null || deleteBlocked}
                onClick={() => void deleteGroup()}
              >
                {TEXTS.orgDelete.button}
              </Button>
            </div>
            {deleteError && <RowError>{deleteError}</RowError>}
          </div>
        </Section>
      )}

      {!members && !head.mine && <ErrorAlert>{T.loadMembersFailed}</ErrorAlert>}
    </Page>
  );
}

function RowError({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="text-destructive mt-1 text-sm break-words">
      {children}
    </p>
  );
}
