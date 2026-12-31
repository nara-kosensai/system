import { useId, useState, type FormEvent } from 'react';
import {
  Badge,
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { Empty, ErrorAlert, Section } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { memberApi, roleLabel, ruleMessage, type MemberHit, type Role } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.memberSearch;

const failure = (e: unknown): string => {
  if (e instanceof ProblemError && e.status === 409) return ruleMessage(e.rule);
  return e instanceof Error ? e.message : T.failed;
};

/** システムを使っている人を探して構成員に足す（10-FR-72）。相手は名字だけを出す */
export function MemberSearch({
  participationId,
  roles,
  onAdded,
}: {
  participationId: string;
  /** 選べる役職（代表者にできるのは管理者だけ） */
  roles: readonly Role[];
  onAdded: () => void;
}) {
  const id = useId();
  const [query, setQuery] = useState('');
  const [role, setRole] = useState<Role>('member');
  const [hits, setHits] = useState<MemberHit[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError('');
    try {
      await fn();
    } catch (e) {
      setError(failure(e));
    } finally {
      setBusy(false);
    }
  };

  const search = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => setHits(await memberApi.search(participationId, query.trim())));
  };

  const add = (hit: MemberHit) =>
    run(async () => {
      await memberApi.add(participationId, hit.personId, role);
      toast.success(T.added(hit.surname));
      setHits(
        (cur) =>
          cur?.map((h) => (h.personId === hit.personId ? { ...h, alreadyMember: true } : h)) ??
          null,
      );
      onAdded();
    });

  return (
    <Section id="org-member-search" title={T.title}>
      <div className="bg-card space-y-3 rounded-lg border p-3">
        <p className="text-muted-foreground text-sm">{T.description}</p>
        <form onSubmit={search} className="flex flex-wrap items-end gap-2">
          <div className="min-w-48 flex-1 space-y-1">
            <Label htmlFor={`${id}-q`}>{T.query}</Label>
            <Input
              id={`${id}-q`}
              type="search"
              className="h-11 sm:h-9"
              value={query}
              maxLength={100}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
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
          <Button type="submit" className="h-11 sm:h-9" disabled={busy || query.trim() === ''}>
            {T.search}
          </Button>
        </form>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        {hits?.length === 0 && <Empty>{T.none}</Empty>}
        {hits && hits.length > 0 && (
          <ul aria-label={T.results} className="divide-y rounded-md border">
            {hits.map((h) => (
              <li key={h.personId} className="flex min-h-11 items-center gap-3 px-3 py-2 text-sm">
                <span className="min-w-0 flex-1 truncate">{h.surname}</span>
                {h.alreadyMember ? (
                  <Badge variant="secondary">{T.already}</Badge>
                ) : (
                  <Button
                    size="sm"
                    className="h-11 sm:h-8"
                    aria-label={T.addAria(h.surname)}
                    disabled={busy}
                    onClick={() => void add(h)}
                  >
                    {T.add}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </Section>
  );
}
