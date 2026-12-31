import { useEffect, useRef, useState } from 'react';
import { useBlocker } from 'react-router';
import { type AdminUser, type Department, type Unit, type UserInput } from '../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert } from '@/components/Page';
import {
  Button,
  Checkbox,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@kosensai/ui';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';
import { GROUP_LABEL, ROSTER_GROUPS, type RosterGroupCode } from '@/lib/groups';

const T = TEXTS.userForm;

export const emptyUser: UserInput = {
  email: '',
  name: '',
  isAdmin: false,
  targetMinutes: null,
  maxMinutes: null,
  groups: [],
  roles: [],
};

export type Role = AdminUser['roles'][number];
/** 所属先の表記。課・班があれば「部門/課・班」（CSV と同じ書き方） */
export const placeName = (departments: Department[], units: Unit[], r: Role) => {
  const dept = departments.find((d) => d.id === r.departmentId)?.name ?? '?';
  const unit = r.unitId === null ? undefined : units.find((x) => x.id === r.unitId);
  return unit ? `${dept}/${unit.name}` : dept;
};
/** 一覧に出す所属の表記。幹部と、希望入力が不要な役職には注記を付ける */
export const roleText = (placeName: string, r: Role) =>
  placeName +
  (r.kind === 'manager'
    ? T.executiveRoleSuffix(
        r.position ? T.positionSuffix(r.position) : '',
        r.requiresAvailability ? '' : T.noInputRoleSuffix,
      )
    : r.requiresAvailability
      ? ''
      : T.noInputRoleNote);

// 分 ⇔ 時間（フォームは時間単位で入力）
export const toHours = (m: number | null) => (m === null ? '' : String(m / 60));
const fromHours = (s: string) => (s.trim() === '' ? null : Math.round(Number(s) * 60));

export function UserForm({
  initial,
  departments,
  units,
  onSaved,
  onDeleted,
  onCancel,
  save,
  remove,
}: {
  initial: UserInput;
  departments: Department[];
  units: Unit[];
  onSaved: (saved: AdminUser) => void;
  onDeleted?: () => void;
  onCancel: () => void;
  save: (u: UserInput) => Promise<AdminUser>;
  remove?: () => Promise<unknown>;
}) {
  const [u, setU] = useState(initial);
  const [target, setTarget] = useState(toHours(initial.targetMinutes));
  const [max, setMax] = useState(toHours(initial.maxMinutes));
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();
  const confirm = useConfirm();

  // 保存しないまま別の画面へ移ろうとしたら、確認する
  const dirty =
    JSON.stringify([u, target, max]) !==
    JSON.stringify([initial, toHours(initial.targetMinutes), toHours(initial.maxMinutes)]);
  const leaving = useRef({ dirty: false, skip: false });
  leaving.current.dirty = dirty;
  const blocker = useBlocker(() => leaving.current.dirty && !leaving.current.skip);
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    void confirm({
      title: T.unsavedChangesTitle,
      description: T.unsavedChangesBody,
      confirmLabel: T.discardAndLeave,
      destructive: true,
    }).then((ok) => (ok ? blocker.proceed() : blocker.reset()));
  }, [blocker, confirm]);

  const role = (id: number) => u.roles.find((r) => r.departmentId === id);
  const toggleDept = (id: number, on: boolean) =>
    setU({
      ...u,
      roles: on
        ? [
            ...u.roles,
            {
              departmentId: id,
              requiresAvailability: true,
              kind: 'general' as const,
              position: null,
              unitId: null,
            },
          ]
        : u.roles.filter((r) => r.departmentId !== id),
    });
  // 執行部・放送部の所属（付けるとき役職は空。空なら保存時に「一般」になる）
  const group = (code: RosterGroupCode) => u.groups.find((g) => g.code === code);
  const toggleGroup = (code: RosterGroupCode, on: boolean) =>
    setU({
      ...u,
      groups: on ? [...u.groups, { code, title: '' }] : u.groups.filter((g) => g.code !== code),
    });
  const setGroupTitle = (code: RosterGroupCode, title: string) =>
    setU({
      ...u,
      groups: u.groups.map((g) => (g.code === code ? { ...g, title } : g)),
    });
  const setRequires = (id: number, v: boolean) =>
    setU({
      ...u,
      roles: u.roles.map((r) => (r.departmentId === id ? { ...r, requiresAvailability: v } : r)),
    });

  // 幹部にしても、希望入力などシフトの扱いは変わらない。一般に戻したら、ポジションは消す
  const setManager = (id: number, manager: boolean) =>
    setU({
      ...u,
      roles: u.roles.map((r) =>
        r.departmentId === id
          ? {
              ...r,
              kind: manager ? 'manager' : 'general',
              position: null,
            }
          : r,
      ),
    });
  const setUnit = (id: number, unitId: number | null) =>
    setU({
      ...u,
      roles: u.roles.map((r) => (r.departmentId === id ? { ...r, unitId } : r)),
    });
  const setPosition = (id: number, text: string) =>
    setU({
      ...u,
      roles: u.roles.map((r) => (r.departmentId === id ? { ...r, position: text || null } : r)),
    });
  function submit(e: React.FormEvent) {
    e.preventDefault();
    const targetMinutes = fromHours(target);
    const maxMinutes = fromHours(max);
    if ([targetMinutes, maxMinutes].some((v) => v !== null && (!Number.isFinite(v) || v < 0)))
      return setLocalError(T.hoursNonNegativeError);
    if (targetMinutes !== null && maxMinutes !== null && maxMinutes < targetMinutes)
      return setLocalError(T.limitAtLeastGoalError);
    setLocalError('');
    const groups = u.groups.map((g) => ({ code: g.code, title: g.title.trim() }));
    void run(() => save({ ...u, targetMinutes, maxMinutes, groups }), {
      success: T.savedToast,
      onSuccess: (saved) => {
        leaving.current.skip = true;
        onSaved(saved);
      },
    });
  }
  async function del() {
    const ok = await confirm({
      title: T.deleteUserTitle(initial.name),
      description: T.deleteUserBody,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok)
      await run(remove!, {
        success: T.deletedToast,
        onSuccess: () => {
          leaving.current.skip = true;
          onDeleted?.();
        },
      });
  }

  return (
    <form className="space-y-4" onSubmit={submit}>
      <div className="grid gap-1.5">
        <Label htmlFor="u-email">{T.emailLabel}</Label>
        <Input
          id="u-email"
          type="email"
          required
          value={u.email}
          onChange={(e) => setU({ ...u, email: e.target.value })}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="u-name">{T.nameLabel}</Label>
        <Input
          id="u-name"
          required
          value={u.name}
          onChange={(e) => setU({ ...u, name: e.target.value })}
        />
      </div>
      <div className="flex items-center gap-2">
        <Checkbox
          id="u-admin"
          checked={u.isAdmin}
          onCheckedChange={(v) => setU({ ...u, isAdmin: v === true })}
        />
        <Label htmlFor="u-admin">{T.adminLabel}</Label>
      </div>
      <div className="grid grid-cols-2 gap-3">
        <div className="grid gap-1.5">
          <Label htmlFor="u-target">{T.goalHoursLabel}</Label>
          <Input
            id="u-target"
            inputMode="decimal"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="u-max">{T.limitHoursLabel}</Label>
          <Input
            id="u-max"
            inputMode="decimal"
            value={max}
            onChange={(e) => setMax(e.target.value)}
          />
        </div>
      </div>
      <fieldset className="space-y-2">
        <legend className="mb-1 text-sm font-medium">{T.departmentRoleLegend}</legend>
        <p className="text-muted-foreground text-xs">{T.executiveNote}</p>
        {departments.map((d) => {
          const deptUnits = units.filter((x) => x.departmentId === d.id);
          return (
            <div key={d.id} className="flex flex-wrap items-center gap-x-6 gap-y-1">
              <div className="flex min-w-32 items-center gap-2">
                <Checkbox
                  id={`d-${d.id}`}
                  checked={!!role(d.id)}
                  onCheckedChange={(v) => toggleDept(d.id, v === true)}
                />
                <Label htmlFor={`d-${d.id}`}>{d.name}</Label>
              </div>
              {role(d.id) && (
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                  {deptUnits.length > 0 && (
                    <Select
                      value={String(role(d.id)!.unitId ?? 'none')}
                      onValueChange={(v) => setUnit(d.id, v === 'none' ? null : Number(v))}
                    >
                      <SelectTrigger
                        size="sm"
                        className="w-40"
                        aria-label={TEXTS.common.divisionsOf(d.name)}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="none">{T.noSubsectionOption}</SelectItem>
                        {deptUnits.map((x) => (
                          <SelectItem key={x.id} value={String(x.id)}>
                            {x.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={`m-${d.id}`}
                      checked={role(d.id)!.kind === 'manager'}
                      onCheckedChange={(v) => setManager(d.id, v === true)}
                    />
                    <Label htmlFor={`m-${d.id}`} className="font-normal">
                      {T.executiveLabel}
                    </Label>
                  </div>
                  {role(d.id)!.kind === 'manager' && (
                    <Input
                      aria-label={TEXTS.userForm.positionIn(d.name)}
                      placeholder={T.positionPlaceholder}
                      maxLength={50}
                      className="h-8 w-56"
                      value={role(d.id)!.position ?? ''}
                      onChange={(e) => setPosition(d.id, e.target.value)}
                    />
                  )}
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={`r-${d.id}`}
                      checked={role(d.id)!.requiresAvailability}
                      onCheckedChange={(v) => setRequires(d.id, v === true)}
                    />
                    <Label htmlFor={`r-${d.id}`} className="text-muted-foreground font-normal">
                      {TEXTS.userForm.requestRequired}
                    </Label>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </fieldset>
      <fieldset className="space-y-2">
        <legend className="mb-1 text-sm font-medium">{TEXTS.userForm.groupsLegend}</legend>
        <p className="text-muted-foreground text-xs">{TEXTS.userForm.groupsNote}</p>
        {ROSTER_GROUPS.map((code) => {
          const g = group(code);
          return (
            <div key={code} className="flex flex-wrap items-center gap-x-6 gap-y-1">
              <div className="flex min-w-32 items-center gap-2">
                <Checkbox
                  id={`g-${code}`}
                  aria-label={GROUP_LABEL[code]}
                  checked={!!g}
                  onCheckedChange={(v) => toggleGroup(code, v === true)}
                />
                <Label htmlFor={`g-${code}`}>{GROUP_LABEL[code]}</Label>
              </div>
              {g && (
                <Input
                  aria-label={TEXTS.userForm.titleIn(GROUP_LABEL[code])}
                  placeholder={TEXTS.userForm.titlePlaceholder}
                  maxLength={100}
                  className="h-8 w-56"
                  value={g.title}
                  onChange={(e) => setGroupTitle(code, e.target.value)}
                />
              )}
            </div>
          );
        })}
      </fieldset>
      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <div className="grid grid-cols-2 gap-2 sm:flex sm:justify-end">
        <Button type="button" variant="outline" onClick={onCancel}>
          {T.cancelButton}
        </Button>
        <Button type="submit" disabled={pending}>
          {pending ? T.savingButton : TEXTS.common.save}
        </Button>
      </div>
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
            {T.deleteUserButton}
          </Button>
        </div>
      )}
    </form>
  );
}
