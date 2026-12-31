import { useEffect, useState, type FormEvent } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import { Badge, Button, Combobox, Input, Label, toast } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import { PersonAvatar } from '@/components/PersonAvatar';
import { personApi } from '@/lib/adminPeople';
import { fmtDateTime } from '@/lib/datetime';
import type { PersonHit } from '@/lib/documentsAdmin';
import { stagingAccessApi, type StagingAccess, type StagingAccessGroup } from '@/lib/stagingAccess';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.stagingAccess;

/** ステージング環境に入れる人の管理（管理者。SPEC-26）。変えると、すぐに Cloudflare Access に反映される */
export function AdminStagingAccess() {
  const { groups } = useLoaderData<StagingAccess>();
  return (
    <Page width="mid">
      <PageHeader
        title={T.title}
        intro={T.intro}
        refresh
        back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
      />
      {groups.length === 0 ? (
        <Notice kind="warning" title={T.notConfigured}>
          {T.notConfiguredHint}
        </Notice>
      ) : (
        <>
          <p className="text-muted-foreground text-sm">{T.emailNote}</p>
          {groups.map((g) => (
            <GroupSection key={g.id} group={g} />
          ))}
        </>
      )}
    </Page>
  );
}

function GroupSection({ group }: { group: StagingAccessGroup }) {
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const { members, guests, syncError } = group;
  // KOS の人と外部の人を、同じ一覧に並べる
  const rows = [
    ...members.map((m) => ({
      key: `person-${m.personId}`,
      name: m.displayName,
      email: m.email,
      active: m.active,
      external: false,
      personId: m.personId,
      remove: () => void drop(m.displayName, () => stagingAccessApi.remove(group.id, m.personId)),
    })),
    ...guests.map((g) => ({
      key: `guest-${g.id}`,
      name: g.name,
      email: g.email,
      active: g.active,
      external: true,
      personId: null,
      remove: () => void drop(g.name, () => stagingAccessApi.removeGuest(group.id, g.id)),
    })),
  ];

  // 変更は残っていても、Cloudflare に反映できていないことがある。そのときは「できました」と言わない
  const apply = (fn: () => Promise<StagingAccessGroup>, done: string) =>
    run(fn, {
      onSuccess: (g) => {
        if (g.syncError) toast.error(T.syncFailedTitle);
        else toast.success(done);
        void revalidate();
      },
    });

  const drop = async (name: string, fn: () => Promise<StagingAccessGroup>) => {
    const ok = await confirm({
      title: T.removeTitle(name),
      description: T.removeDescription,
      confirmLabel: T.remove,
      destructive: true,
    });
    if (ok) void apply(fn, T.removed(name));
  };

  return (
    <Section
      title={group.name}
      id={`staging-${group.id}`}
      aside={TEXTS.adminStagingAccess.countPeople(rows.length)}
    >
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {syncError && (
        <Notice kind="error" title={T.syncFailedTitle}>
          <p>{T.syncFailed[syncError]}</p>
          <Button
            variant="outline"
            size="sm"
            className="mt-2"
            disabled={pending}
            onClick={() => void apply(() => stagingAccessApi.sync(group.id), T.resynced)}
          >
            {T.resync}
          </Button>
        </Notice>
      )}
      <PersonSearch
        id={`staging-search-${group.id}`}
        exclude={members.map((m) => m.personId)}
        disabled={pending}
        onSelect={(p) =>
          void apply(() => stagingAccessApi.add(group.id, p.id), T.added(p.displayName))
        }
      />
      <GuestForm
        id={`staging-guest-${group.id}`}
        groupId={group.id}
        disabled={pending}
        onSaved={(g, name) => {
          if (g.syncError) toast.error(T.syncFailedTitle);
          else toast.success(T.guestAdded(name));
          void revalidate();
        }}
      />
      {rows.length === 0 ? (
        <Empty>{T.empty}</Empty>
      ) : (
        <ul className="bg-card divide-y rounded-lg border" aria-label={group.name}>
          {rows.map((r) => (
            <li key={r.key} className="flex items-center gap-3 px-4 py-3 text-sm">
              {r.personId && <PersonAvatar personId={r.personId} name={r.name} />}
              <div className="min-w-0 flex-1">
                <p className="font-medium break-words">{r.name}</p>
                <p className="text-muted-foreground text-xs break-all">{r.email}</p>
                <div className="flex flex-wrap gap-1">
                  {r.external && <Badge variant="outline">{T.guestBadge}</Badge>}
                  {!r.active && <Badge variant="secondary">{T.inactive}</Badge>}
                </div>
              </div>
              <Button
                variant="outline"
                size="sm"
                className="h-11 sm:h-8"
                disabled={pending}
                onClick={r.remove}
                aria-label={T.removeLabel(r.name, group.name)}
              >
                {T.remove}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <p className="text-muted-foreground text-xs">
        {T.syncedAt}: {fmtDateTime(group.syncedAt, T.never)}
      </p>
    </Section>
  );
}

/** KOS に登録していない外部の人を、名前とメールアドレスで入れる。送れたら空に戻し、失敗したら入力を残す */
function GuestForm({
  id,
  groupId,
  disabled,
  onSaved,
}: {
  id: string;
  groupId: string;
  disabled: boolean;
  onSaved: (g: StagingAccessGroup, name: string) => void;
}) {
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const { run, pending, error } = useAction();

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (pending || disabled) return;
    const body = { name: name.trim(), email: email.trim() };
    void run(() => stagingAccessApi.addGuest(groupId, body), {
      onSuccess: (g) => {
        setName('');
        setEmail('');
        onSaved(g, body.name);
      },
    });
  };

  return (
    <form onSubmit={submit} className="space-y-2 rounded-lg border p-3">
      <p className="text-sm font-medium">{T.guestTitle}</p>
      <p className="text-muted-foreground text-xs">{T.guestHelp}</p>
      <div className="grid gap-2 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
        <div className="space-y-1">
          <Label htmlFor={`${id}-name`}>{T.guestName}</Label>
          <Input
            id={`${id}-name`}
            value={name}
            required
            onChange={(e) => setName(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor={`${id}-email`}>{T.guestEmail}</Label>
          <Input
            id={`${id}-email`}
            type="email"
            value={email}
            required
            onChange={(e) => setEmail(e.target.value)}
          />
        </div>
        <Button type="submit" className="h-11 sm:h-9" disabled={disabled || pending}>
          {T.guestAdd}
        </Button>
      </div>
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </form>
  );
}

/** 人を探して選ぶ欄。入力が止まってから探し、古い結果は捨てる */
function PersonSearch({
  id,
  exclude,
  disabled,
  onSelect,
}: {
  id: string;
  exclude: string[];
  disabled: boolean;
  onSelect: (p: PersonHit) => void;
}) {
  const [query, setQuery] = useState('');
  const [found, setFound] = useState<PersonHit[]>([]);
  const [state, setState] = useState<'idle' | 'searching' | 'failed'>('idle');
  const q = query.trim();

  useEffect(() => {
    setFound([]);
    if (q === '') {
      setState('idle');
      return;
    }
    let alive = true;
    setState('searching');
    const t = setTimeout(() => {
      personApi.search(q).then(
        (r) => {
          if (!alive) return;
          setFound(r);
          setState('idle');
        },
        () => alive && setState('failed'),
      );
    }, 200);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [q]);

  return (
    <div className="space-y-2">
      <label htmlFor={id} className="text-sm font-medium">
        {T.find}
      </label>
      <Combobox
        id={id}
        label={T.find}
        placeholder={T.placeholder}
        query={query}
        onQueryChange={setQuery}
        items={found
          .filter((p) => !exclude.includes(p.id))
          .map((p) => ({ value: p.id, label: p.displayName, hint: p.email }))}
        loading={state === 'searching'}
        emptyText={T.noHit}
        onSelect={(item) => {
          const p = found.find((x) => x.id === item.value);
          if (p && !disabled) onSelect(p);
          setQuery('');
        }}
      />
      {state === 'failed' && <ErrorAlert>{T.searchFailed}</ErrorAlert>}
    </div>
  );
}
