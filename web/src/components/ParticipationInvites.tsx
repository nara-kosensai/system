import { useId, useState } from 'react';
import {
  Button,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Section } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { DEFAULT_EXPIRY_DAYS, EXPIRY_OPTIONS, expiresAtFromDays } from '@/lib/invite';
import { inviteApi, type InviteLink } from '@/lib/inviteApi';
import { roleLabel, type Role } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.orgInvite;
const DAYS = EXPIRY_OPTIONS.map((o) => ({ value: String(o.days), label: o.label }));

/** 団体の招待コード（10-FR-51）。代表者と管理者が発行する。使った人は、承認なしで選んだ役割の構成員になる */
export function ParticipationInvites({
  participationId,
  initial,
  roles,
}: {
  participationId: string;
  initial: InviteLink[];
  /** 選べる役割（代表者にできるのは管理者だけ） */
  roles: readonly Role[];
}) {
  const id = useId();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [links, setLinks] = useState(initial);
  const [role, setRole] = useState<Role>('member');
  const [days, setDays] = useState(String(DEFAULT_EXPIRY_DAYS));

  const issue = () =>
    run(
      () =>
        inviteApi.create({
          affiliation: 'student',
          participationId,
          role,
          expiresAt: expiresAtFromDays(Number(days)),
        }),
      {
        success: T.issued,
        onSuccess: (link) => setLinks((cur) => [link, ...cur]),
      },
    );

  const revoke = async (link: InviteLink) => {
    const ok = await confirm({
      title: T.revokeTitle,
      description: T.revokeDescription,
      confirmLabel: T.revoke,
      destructive: true,
    });
    if (!ok) return;
    await run(() => inviteApi.revoke(link.id), {
      success: T.revoked,
      onSuccess: () => setLinks((cur) => cur.filter((l) => l.id !== link.id)),
    });
  };

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(T.copied);
    } catch {
      toast.error(T.copyFailed);
    }
  };

  return (
    <Section id="org-invites" title={T.title}>
      <div className="bg-card space-y-3 rounded-lg border p-3">
        <p className="text-muted-foreground text-sm">{T.description}</p>
        <div className="flex flex-wrap items-end gap-2">
          <div className="space-y-1">
            <Label htmlFor={`${id}-role`}>{T.role}</Label>
            <Select
              value={role}
              onValueChange={(v) => v && setRole(v)}
              items={roles.map((r) => ({ value: r, label: roleLabel(r) }))}
            >
              <SelectTrigger id={`${id}-role`} className="h-11 w-40 sm:h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {roles.map((r) => (
                  <SelectItem key={r} value={r}>
                    {roleLabel(r)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor={`${id}-days`}>{T.expiry}</Label>
            <Select value={days} onValueChange={(v) => v && setDays(v)} items={DAYS}>
              <SelectTrigger id={`${id}-days`} className="h-11 w-36 sm:h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {DAYS.map((d) => (
                  <SelectItem key={d.value} value={d.value}>
                    {d.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Button className="h-11 sm:h-9" disabled={pending} onClick={() => void issue()}>
            {T.issue}
          </Button>
        </div>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        {links.length > 0 && (
          <>
            <p className="text-muted-foreground text-sm">{T.howTo}</p>
            <ul aria-label={T.listLabel} className="divide-y rounded-md border">
              {links.map((l) => (
                <li
                  key={l.id}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm"
                >
                  {l.code ? (
                    <>
                      <code className="bg-muted rounded px-2 py-1 text-lg tracking-widest">
                        {l.code}
                      </code>
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-11 sm:h-8"
                        aria-label={T.copyCode(l.code)}
                        onClick={() => void copy(l.code ?? '')}
                      >
                        {T.copy}
                      </Button>
                    </>
                  ) : (
                    <span className="text-muted-foreground">{T.codeHidden}</span>
                  )}
                  <span className="font-medium">{roleLabel(l.role ?? '')}</span>
                  <span className="text-muted-foreground">{T.until(mdhm(l.expiresAt))}</span>
                  <span className="text-muted-foreground">{T.uses(l.uses)}</span>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="ml-auto h-11 sm:h-8"
                    disabled={pending}
                    onClick={() => void revoke(l)}
                  >
                    {T.revoke}
                  </Button>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Section>
  );
}
