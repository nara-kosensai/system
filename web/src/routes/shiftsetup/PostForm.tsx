import { TEXTS } from '@/lib/texts';
import { useMemo, useState } from 'react';
import type { AdminUser, Department, PostInput } from '../../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert } from '@/components/Page';
import { Button, Checkbox, Input, Label } from '@kosensai/ui';
import { useAction } from '@/lib/useAction';

const T = TEXTS.shiftsetupPostForm;

export function PostForm({
  initial,
  departmentId,
  departments,
  users,
  save,
  remove,
  onDone,
}: {
  initial: PostInput;
  /** 持ち場の部門 */
  departmentId: number;
  departments: Department[];
  users: AdminUser[];
  save: (p: PostInput) => Promise<unknown>;
  remove?: () => Promise<unknown>;
  onDone: () => void;
}) {
  const [name, setName] = useState(initial.name);
  const [restricted, setRestricted] = useState(initial.restricted);
  const [members, setMembers] = useState(new Set(initial.memberIds));
  const [shared, setShared] = useState(new Set(initial.sharedDepartmentIds));
  const [query, setQuery] = useState('');
  const others = departments.filter((d) => d.id !== departmentId);
  // メンバーの候補は、持ち場の部門と合同の部門の所属者
  const candidates = useMemo(
    () =>
      users.filter((u) =>
        u.roles.some((r) => r.departmentId === departmentId || shared.has(r.departmentId)),
      ),
    [users, departmentId, shared],
  );
  const [localError, setLocalError] = useState('');
  const { run, pending, error: actionError } = useAction();
  const confirm = useConfirm();
  const error = localError || actionError;
  const shown = useMemo(
    () => candidates.filter((u) => u.name.includes(query) || u.email.includes(query)),
    [candidates, query],
  );

  async function del() {
    const ok = await confirm({
      title: TEXTS.shiftPost.deleteConfirm,
      description: T.postHasSlotsNote,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok) await run(remove!, { success: T.postDeletedToast, onSuccess: onDone });
  }
  const toggle = (id: number, on: boolean) =>
    setMembers((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        // 合同の部門を外した人など、もう候補でない人は送らない
        const memberIds = restricted
          ? [...members].filter((id) => candidates.some((u) => u.id === id))
          : [];
        if (restricted && memberIds.length === 0) return setLocalError(TEXTS.shiftSetup.selectOne);
        setLocalError('');
        void run(
          () =>
            save({
              name,
              restricted,
              memberIds,
              sharedDepartmentIds: [...shared].sort((a, b) => a - b),
            }),
          { success: T.postSavedToast, onSuccess: onDone },
        );
      }}
    >
      <div className="grid gap-1.5">
        <Label htmlFor="post-name">{TEXTS.common.name}</Label>
        <Input id="post-name" required value={name} onChange={(e) => setName(e.target.value)} />
      </div>
      {others.length > 0 && (
        <fieldset className="grid gap-1.5">
          <legend className="mb-1.5 text-sm font-medium">{T.jointDepartmentsLegend}</legend>
          <ul className="flex flex-wrap gap-x-4 gap-y-2">
            {others.map((d) => (
              <li key={d.id} className="flex min-h-11 items-center gap-2 sm:min-h-8">
                <Checkbox
                  id={`shared-${d.id}`}
                  checked={shared.has(d.id)}
                  onCheckedChange={(v) =>
                    setShared((prev) => {
                      const next = new Set(prev);
                      if (v === true) next.add(d.id);
                      else next.delete(d.id);
                      return next;
                    })
                  }
                />
                <Label htmlFor={`shared-${d.id}`} className="font-normal">
                  {d.name}
                </Label>
              </li>
            ))}
          </ul>
        </fieldset>
      )}
      <div className="grid gap-1.5">
        <Label>{T.eligibleMembersLabel}</Label>
        <div className="grid grid-cols-2 gap-2">
          <Button
            type="button"
            variant={restricted ? 'outline' : 'default'}
            onClick={() => setRestricted(false)}
          >
            {TEXTS.shiftSetup.anyone}
          </Button>
          <Button
            type="button"
            variant={restricted ? 'default' : 'outline'}
            onClick={() => setRestricted(true)}
          >
            {TEXTS.shiftSetup.someone}
          </Button>
        </div>
      </div>
      {restricted && (
        <div className="space-y-2">
          <div className="flex items-center gap-2">
            <Input
              placeholder={T.filterByNameEmail}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setMembers((prev) => new Set([...prev, ...shown.map((u) => u.id)]))}
            >
              {T.selectAllShown}
            </Button>
          </div>
          <p className="text-muted-foreground text-xs">{T.selectedCount(members.size)}</p>
          <ul className="max-h-72 overflow-y-auto rounded-md border p-2">
            {shown.map((u) => (
              <li key={u.id} className="flex min-h-11 items-center gap-2 sm:min-h-8">
                <Checkbox
                  id={`m-${u.id}`}
                  checked={members.has(u.id)}
                  onCheckedChange={(v) => toggle(u.id, v === true)}
                />
                <Label htmlFor={`m-${u.id}`} className="font-normal">
                  {u.name}
                  <span className="text-muted-foreground ml-2 text-xs">{u.email}</span>
                </Label>
              </li>
            ))}
            {shown.length === 0 && (
              <li className="text-muted-foreground text-sm">{TEXTS.common.noMatch}</li>
            )}
          </ul>
        </div>
      )}
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <Button type="submit" className="w-full sm:w-fit" disabled={pending}>
        {pending ? T.savingLabel : TEXTS.common.save}
      </Button>
      {/* 押し間違えないよう、削除は保存から離して置く */}
      {remove && (
        <div className="border-t pt-4">
          <Button
            type="button"
            variant="outline"
            className="text-destructive w-full sm:w-fit"
            disabled={pending}
            onClick={() => void del()}
          >
            {TEXTS.shiftPost.removePost}
          </Button>
        </div>
      )}
    </form>
  );
}
