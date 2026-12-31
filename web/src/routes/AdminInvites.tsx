import { useState } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import {
  inviteApi,
  type CreatedInviteLink,
  type InviteLicenseGroup,
  type InviteLink,
  type InviteTarget,
} from '@/lib/inviteApi';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
} from '@kosensai/ui';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';
import { rolesFor } from '@/lib/orgs';
import { GROUP_LABEL, ROSTER_GROUPS } from '@/lib/groups';
import {
  AFFILIATION_LABEL,
  EMPTY_INVITE_FORM,
  EXPIRY_OPTIONS,
  ROLE_LABEL,
  STATUS_LABEL,
  STATUS_VARIANT,
  formatDateTime,
  toCreateBody,
  type InviteForm,
} from '@/lib/invite';

const T = TEXTS.adminInvites;

export type AdminInvitesData = { links: InviteLink[]; targets: InviteTarget[] };

/** 招待コード。所属（と、任意で参加の役割）と期限を決めたコードを作る。使えるコードは一覧でも見られる。取り消しは確認してから */
export function AdminInvites() {
  const { links, targets } = useLoaderData<AdminInvitesData>();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const create = useAction();
  const revoke = useAction();
  const [form, setForm] = useState<InviteForm>(EMPTY_INVITE_FORM);
  const [created, setCreated] = useState<CreatedInviteLink | null>(null);

  const set = <K extends keyof InviteForm>(k: K, v: InviteForm[K]) =>
    setForm((cur) => ({ ...cur, [k]: v }));

  // 選んだ参加の種類で使える役職だけを出す（10-FR-81）
  const kindOf = (id: string) => targets.find((t) => t.participationId === id)?.kind;
  const kind = kindOf(form.participationId);
  const roles: string[] = kind ? rolesFor(kind) : Object.keys(ROLE_LABEL);

  /** 参加を選ぶ。今の役職がその種類で使えなければ、構成員に戻す */
  const pickParticipation = (id: string) =>
    setForm((cur) => {
      const next = kindOf(id);
      const keep = !next || (rolesFor(next) as string[]).includes(cur.role);
      return { ...cur, participationId: id, role: keep ? cur.role : 'member' };
    });

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    void create.run(() => inviteApi.create(toCreateBody(form)), {
      success: T.inviteCreated,
      onSuccess: (c) => {
        setCreated(c);
        setForm(EMPTY_INVITE_FORM);
        void revalidate();
      },
    });
  };

  const copy = async (code: string) => {
    try {
      await navigator.clipboard.writeText(code);
      toast.success(T.inviteCopied);
    } catch {
      toast.error(T.copyFailed);
    }
  };

  const cancel = async (link: InviteLink) => {
    const ok = await confirm({
      title: T.confirmRevokeInvite,
      description: T.revokeInviteDescription,
      confirmLabel: T.revokeAction,
      destructive: true,
    });
    if (!ok) return;
    void revoke.run(() => inviteApi.revoke(link.id), {
      success: T.inviteRevoked,
      onSuccess: () => void revalidate(),
    });
  };

  return (
    <Page wide>
      <PageHeader
        title={T.invitesTitle}
        note={T.invitesNote}
        actions={
          <Button asChild variant="outline">
            <Link to="/admin/people/unused">{TEXTS.unusedPeople.title}</Link>
          </Button>
        }
      />

      <Card>
        <CardHeader>
          <CardTitle>{T.createInviteTitle}</CardTitle>
          <CardDescription>{TEXTS.adminInvites.createDescription}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="grid gap-4 sm:grid-cols-2">
            <div className="grid gap-2">
              <Label htmlFor="invite-label">{T.inviteNameLabel}</Label>
              <Input
                id="invite-label"
                maxLength={100}
                placeholder={T.inviteNamePlaceholder}
                value={form.label}
                onChange={(e) => set('label', e.target.value)}
              />
            </div>
            <div className="grid gap-2">
              <Label>{T.affiliationLabel}</Label>
              <Select
                value={form.affiliation}
                onValueChange={(v) => set('affiliation', v as InviteForm['affiliation'])}
              >
                <SelectTrigger className="w-full" aria-label={T.affiliationLabel}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(Object.keys(AFFILIATION_LABEL) as InviteForm['affiliation'][]).map((a) => (
                    <SelectItem key={a} value={a}>
                      {AFFILIATION_LABEL[a]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label>{T.participationOptionalLabel}</Label>
              <Select
                value={form.participationId || 'none'}
                disabled={form.licenseGroup !== ''}
                onValueChange={(v) => pickParticipation(v === 'none' ? '' : String(v))}
              >
                <SelectTrigger className="w-full" aria-label={T.participationAria}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{T.noParticipation}</SelectItem>
                  {targets.map((t) => (
                    <SelectItem key={t.participationId} value={t.participationId}>
                      {T.targetOption(t.organizationName, t.participationName)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label>{T.participationRoleLabel}</Label>
              <Select
                value={form.role}
                disabled={!form.participationId}
                onValueChange={(v) => set('role', String(v))}
              >
                <SelectTrigger className="w-full" aria-label={T.participationRoleLabel}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {roles.map((r) => (
                    <SelectItem key={r} value={r}>
                      {ROLE_LABEL[r]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label>{TEXTS.adminInvites.groupOptional}</Label>
              <Select
                value={form.licenseGroup || 'none'}
                disabled={form.participationId !== ''}
                onValueChange={(v) =>
                  set('licenseGroup', v === 'none' ? '' : (v as InviteLicenseGroup))
                }
              >
                <SelectTrigger className="w-full" aria-label={TEXTS.adminInvites.groupOptional}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{T.noRoleAdded}</SelectItem>
                  {ROSTER_GROUPS.map((g) => (
                    <SelectItem key={g} value={g}>
                      {GROUP_LABEL[g]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="invite-license-title">{TEXTS.adminInvites.titleInGroup}</Label>
              <Input
                id="invite-license-title"
                maxLength={100}
                placeholder={T.roleExample}
                required={form.licenseGroup !== ''}
                disabled={form.licenseGroup === ''}
                value={form.licenseTitle}
                onChange={(e) => set('licenseTitle', e.target.value)}
              />
            </div>
            <div className="grid gap-2">
              <Label>{T.expiryLabel}</Label>
              <Select
                value={String(form.expiresDays)}
                onValueChange={(v) => set('expiresDays', Number(v))}
              >
                <SelectTrigger className="w-full" aria-label={T.expiryLabel}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {EXPIRY_OPTIONS.map((o) => (
                    <SelectItem key={o.days} value={String(o.days)}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="invite-max">{T.useLimitLabel}</Label>
              <Input
                id="invite-max"
                type="number"
                min={1}
                max={10000}
                inputMode="numeric"
                placeholder={T.noLimitPlaceholder}
                value={form.maxUses}
                onChange={(e) => set('maxUses', e.target.value)}
              />
            </div>
            <div className="sm:col-span-2">
              <Button
                type="submit"
                disabled={
                  create.pending || (form.licenseGroup !== '' && form.licenseTitle.trim() === '')
                }
              >
                {T.createInviteTitle}
              </Button>
            </div>
          </form>
          {create.error && <ErrorAlert>{create.error}</ErrorAlert>}
          {created && (
            <div className="mt-4 grid gap-2 rounded-lg border p-4">
              <p className="text-sm">
                {T.codeCreatedHelp(formatDateTime(created.expiresAt), TEXTS.join.title)}
              </p>
              <code className="bg-muted rounded px-2 py-2 text-center text-2xl tracking-widest">
                {created.code}
              </code>
              <div>
                <Button variant="outline" onClick={() => void copy(created.code)}>
                  {T.copyCode}
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <div className="mt-6">
        <h2 className="mb-2 text-base font-semibold">{T.createdInvitesTitle}</h2>
        {links.length === 0 ? (
          <p className="text-sm text-muted-foreground">{T.noInvites}</p>
        ) : (
          <div className="rounded-lg border">
            <Table stack>
              <TableHeader>
                <TableRow>
                  <TableHead>{TEXTS.common.name}</TableHead>
                  <TableHead>{T.affiliationAndParticipation}</TableHead>
                  <TableHead>{TEXTS.common.status}</TableHead>
                  <TableHead>{TEXTS.common.register}</TableHead>
                  <TableHead>{T.expiryLabel}</TableHead>
                  <TableHead>{T.actionsColumn}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {links.map((l) => (
                  <TableRow key={l.id}>
                    <TableCell data-primary>
                      {l.label || T.unnamedInvite}
                      {l.code && (
                        <span className="mt-1 flex items-center gap-2">
                          <code className="bg-muted rounded px-2 py-1 tracking-widest">
                            {l.code}
                          </code>
                          <Button
                            variant="outline"
                            size="sm"
                            aria-label={TEXTS.orgInvite.copyCode(l.code)}
                            onClick={() => void copy(l.code ?? '')}
                          >
                            {TEXTS.orgInvite.copy}
                          </Button>
                        </span>
                      )}
                    </TableCell>
                    <TableCell>
                      {AFFILIATION_LABEL[l.affiliation]}
                      {l.participationName && (
                        <span className="block text-xs text-muted-foreground">
                          {l.organizationName} {T.middleDot} {l.participationName}
                          {l.role && `（${ROLE_LABEL[l.role] ?? l.role}）`}
                        </span>
                      )}
                      {l.licenseGroup && (
                        <span className="block text-xs text-muted-foreground">
                          {TEXTS.adminInvites.groupLine(
                            GROUP_LABEL[l.licenseGroup],
                            l.licenseTitle ?? '',
                          )}
                        </span>
                      )}
                    </TableCell>
                    <TableCell>
                      <Badge variant={STATUS_VARIANT[l.status]}>{STATUS_LABEL[l.status]}</Badge>
                    </TableCell>
                    <TableCell>
                      {l.uses}
                      {T.peopleUnit}
                      {l.maxUses ? T.usageWithLimit(l.maxUses) : ''}
                      {l.users.length > 0 && (
                        <span className="block text-xs text-muted-foreground">
                          {l.users.map((u) => u.displayName).join('、')}
                        </span>
                      )}
                    </TableCell>
                    <TableCell>{formatDateTime(l.expiresAt)}</TableCell>
                    <TableCell>
                      {l.status === 'active' && (
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={revoke.pending}
                          onClick={() => void cancel(l)}
                        >
                          {T.revokeAction}
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
        {revoke.error && <ErrorAlert>{revoke.error}</ErrorAlert>}
      </div>
    </Page>
  );
}
