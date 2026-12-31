import { PersonAvatar } from '@/components/PersonAvatar';
import { TEXTS } from '@/lib/texts';
import { useEffect, useState } from 'react';
import { Link, useLoaderData, useRevalidator, useSearchParams } from 'react-router';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Combobox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  type ComboboxItem,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { EditionSelect } from '@/components/EditionSelect';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import {
  personApi,
  reviewerRoleApi,
  roleApi,
  type AdminFiscalYear,
  type PersonHit,
  type ReviewerRole,
  type RoleAssignmentList,
} from '@/lib/documentsAdmin';
import { useAction } from '@/lib/useAction';

const T = TEXTS.adminFormRoles;

export type AdminFormRolesData = {
  years: AdminFiscalYear[];
  edition: AdminFiscalYear | null;
  /** 審査の担当（決まったものが先、あとは作った順） */
  reviewerRoles: ReviewerRole[];
  /** 担当ごとの年度の担当（人を割り当てられるものだけ） */
  assignments: Record<string, RoleAssignmentList>;
};

/** 名前の例（担当は自由に作る） */
const NAME_EXAMPLES = T.nameExamples;

/**
 * 審査の担当（SPEC-11 11-FR-11・33）: 担当は自由に作り、年度ごとに人を割り当てる。
 * 担当教員は参加ごとに決めるので、ここには出さない（人を割り当てられるものだけ出す）。
 */
export function AdminFormRoles() {
  const { years, edition, reviewerRoles, assignments } = useLoaderData<AdminFormRolesData>();
  const [, setParams] = useSearchParams();
  const [assigning, setAssigning] = useState<ReviewerRole | null>(null);
  const [naming, setNaming] = useState<ReviewerRole | 'new' | null>(null);
  const revalidator = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();

  if (!edition) {
    return (
      <Page wide>
        <PageHeader
          title={T.reviewRolesTitle}
          back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
        />
        <Notice>
          {T.noEditionNotice}
          <Link to="/admin/editions" className="underline">
            {T.createEditionLinkRoles}
          </Link>
        </Notice>
      </Page>
    );
  }

  const assignable = reviewerRoles.filter((r) => r.assignable);
  const remove = async (role: ReviewerRole) => {
    const ok = await confirm({
      title: T.confirmRemoveRole(role.name),
      description: T.removeRoleDescription,
      confirmLabel: TEXTS.common.erase,
      destructive: true,
    });
    if (!ok) return;
    await run(() => reviewerRoleApi.remove(role.key), {
      success: T.roleRemoved(role.name),
      onSuccess: () => void revalidator.revalidate(),
    });
  };

  return (
    <Page wide>
      <PageHeader
        title={T.reviewRolesTitle}
        back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
        note={
          <span>
            {T.rolesIntro}
            {NAME_EXAMPLES}）。 {TEXTS.adminFormRoles.advisorBefore}
            <Link className="underline" to={`/admin/participations?edition=${edition.id}`}>
              {TEXTS.adminFormRoles.orgSettings}
            </Link>
            {TEXTS.adminFormRoles.advisorAfter}
          </span>
        }
      />
      <EditionSelect
        years={years}
        value={edition.id}
        onChange={(id) => setParams({ edition: id })}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button className="h-11 sm:h-9" onClick={() => setNaming('new')}>
          {TEXTS.adminFormRoles.createAssignee}
        </Button>
      </div>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {assignable.length === 0 ? (
        <Notice>{T.noRolesYet}</Notice>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {assignable.map((role) => {
            const list = assignments[role.key] ?? { personIds: [], people: [] };
            return (
              <Card key={role.key}>
                <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
                  <CardTitle className="flex items-center gap-2 text-base">
                    {role.name}
                    {role.builtin && <Badge variant="outline">{T.assignedBadge}</Badge>}
                    {role.inUse && <Badge variant="secondary">{T.usedInStageBadge}</Badge>}
                  </CardTitle>
                  <div className="flex flex-wrap gap-1">
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-11 sm:h-8"
                      onClick={() => setAssigning(role)}
                    >
                      {TEXTS.adminFormRoles.changeAssignee}
                    </Button>
                    {!role.builtin && (
                      <>
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-11 sm:h-8"
                          onClick={() => setNaming(role)}
                        >
                          {TEXTS.adminFormRoles.renameAssignee}
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-11 sm:h-8"
                          disabled={role.inUse || pending}
                          aria-describedby={role.inUse ? `role-inuse-${role.key}` : undefined}
                          onClick={() => void remove(role)}
                        >
                          {TEXTS.adminFormRoles.eraseRole(role.name)}
                        </Button>
                      </>
                    )}
                  </div>
                  {role.inUse && (
                    <p
                      id={`role-inuse-${role.key}`}
                      className="text-muted-foreground w-full text-xs"
                    >
                      {TEXTS.adminForm.roleInUse}
                    </p>
                  )}
                </CardHeader>
                <CardContent>
                  {list.people.length === 0 ? (
                    <p className="text-muted-foreground text-sm">
                      {TEXTS.adminFormRoles.noAssignee}
                    </p>
                  ) : (
                    <ul
                      className="divide-y"
                      aria-label={TEXTS.adminFormRoles.assigneesOf(role.name)}
                    >
                      {list.people.map((p) => (
                        <li key={p.id} className="flex flex-wrap items-center py-2 text-sm">
                          <PersonAvatar personId={p.id} name={p.displayName} className="mr-2" />
                          {p.displayName}
                          <span className="text-muted-foreground ml-2 text-xs">{p.email}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </CardContent>
              </Card>
            );
          })}
        </div>
      )}
      {assigning && (
        <RoleDialog
          key={assigning.key}
          edition={edition}
          role={assigning}
          initial={assignments[assigning.key]?.people ?? []}
          onClose={() => setAssigning(null)}
          onSaved={() => {
            setAssigning(null);
            void revalidator.revalidate();
          }}
        />
      )}
      {naming && (
        <NameDialog
          key={naming === 'new' ? 'new' : naming.key}
          role={naming === 'new' ? null : naming}
          onClose={() => setNaming(null)}
          onSaved={() => {
            setNaming(null);
            void revalidator.revalidate();
          }}
        />
      )}
    </Page>
  );
}

/** 担当の名前を作る・変える（重複は作れない。名前は前後の空白を除いて 1〜50 字） */
function NameDialog({
  role,
  onClose,
  onSaved,
}: {
  /** 変えるときの担当（作るときは null） */
  role: ReviewerRole | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { run, pending, error } = useAction();
  const [name, setName] = useState(role?.name ?? '');
  const trimmed = name.trim();
  const tooLong = [...trimmed].length > 50;
  const invalid = trimmed === '' || tooLong;

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>
            {role ? T.renameRoleTitle : TEXTS.adminFormRoles.createAssignee}
          </DialogTitle>
          <DialogDescription>{T.renameRoleHint(NAME_EXAMPLES)}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <Label htmlFor="role-name">{TEXTS.common.name}</Label>
          <Input
            id="role-name"
            value={name}
            maxLength={200}
            onChange={(e) => setName(e.target.value)}
            aria-invalid={tooLong}
            aria-describedby={tooLong ? 'role-name-err' : undefined}
            placeholder={T.namePlaceholder}
          />
          {tooLong && (
            <p id="role-name-err" className="text-destructive text-xs">
              {T.nameTooLong}
            </p>
          )}
        </div>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {T.discardAction}
          </Button>
          <Button
            disabled={pending || invalid}
            onClick={() =>
              void run(
                () =>
                  role
                    ? reviewerRoleApi.rename(role.key, trimmed)
                    : reviewerRoleApi.create(trimmed),
                {
                  success: role ? T.roleRenamed : T.roleCreated(trimmed),
                  onSuccess: onSaved,
                },
              )
            }
          >
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** 一つの担当の人を入れ替える（全部置き換え。人の名前・メールで探して選ぶ） */
function RoleDialog({
  edition,
  role,
  initial,
  onClose,
  onSaved,
}: {
  edition: AdminFiscalYear;
  role: ReviewerRole;
  initial: PersonHit[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const { run, pending, error } = useAction();
  const [selected, setSelected] = useState<PersonHit[]>(initial);
  const [query, setQuery] = useState('');
  const [found, setFound] = useState<PersonHit[]>([]);
  const [searching, setSearching] = useState(false);

  // 入力が止まってから探す（古い結果は捨てる）
  useEffect(() => {
    if (query.trim() === '') {
      setFound([]);
      setSearching(false);
      return;
    }
    let alive = true;
    setSearching(true);
    const t = setTimeout(() => {
      personApi
        .search(query.trim())
        .then(
          (r) => {
            if (alive) setFound(r);
          },
          () => alive && setFound([]),
        )
        .finally(() => alive && setSearching(false));
    }, 200);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [query]);

  const items: ComboboxItem[] = found
    .filter((p) => !selected.some((s) => s.id === p.id))
    .map((p) => ({ value: p.id, label: p.displayName, hint: p.email }));

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{TEXTS.adminFormRoles.assigneesOf(role.name)}</DialogTitle>
          <DialogDescription>{T.roleDialogIntro(edition.number)}</DialogDescription>
        </DialogHeader>
        <div className="space-y-2">
          <label htmlFor="role-search" className="text-sm font-medium">
            {T.searchPersonLabel}
          </label>
          <Combobox
            id="role-search"
            label={TEXTS.common.findPerson}
            placeholder={T.searchPersonPlaceholder}
            query={query}
            onQueryChange={setQuery}
            items={items}
            loading={searching}
            emptyText={TEXTS.common.noMatch}
            onSelect={(item) => {
              const p = found.find((x) => x.id === item.value);
              if (p) setSelected((cur) => [...cur, p]);
              setQuery('');
            }}
          />
        </div>
        <div>
          <h3 className="mb-1 text-sm font-medium">{T.rolePeopleCount(selected.length)}</h3>
          {selected.length === 0 ? (
            <p className="text-muted-foreground text-sm">{T.notSelected}</p>
          ) : (
            <ul
              className="divide-y rounded-lg border"
              aria-label={TEXTS.adminFormRoles.selectedAssignee}
            >
              {selected.map((p) => (
                <li key={p.id} className="flex items-center gap-2 p-2">
                  <PersonAvatar personId={p.id} name={p.displayName} />
                  <span className="min-w-0 flex-1 text-sm break-words">
                    {p.displayName}
                    <span className="text-muted-foreground ml-2 text-xs">{p.email}</span>
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-11 sm:h-8"
                    onClick={() => setSelected((cur) => cur.filter((x) => x.id !== p.id))}
                  >
                    {TEXTS.adminFormRoles.removePerson(p.displayName)}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {T.discardAction}
          </Button>
          <Button
            disabled={pending}
            onClick={() =>
              void run(
                () =>
                  roleApi.set(
                    edition.id,
                    role.key,
                    selected.map((p) => p.id),
                  ),
                {
                  success: T.roleAssignmentSaved(role.name),
                  onSuccess: onSaved,
                },
              )
            }
          >
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
