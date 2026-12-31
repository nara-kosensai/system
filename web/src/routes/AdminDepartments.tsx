import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Input,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import { useState } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import {
  departmentApi,
  unitApi,
  type AdminUser,
  type Department,
  type Slot,
  type Unit,
} from '../api';

const T = TEXTS.adminDepartments;

export type AdminDepartmentsData = {
  departments: Department[];
  units: Unit[];
  users: AdminUser[];
  slots: Slot[];
};

/** 部門の課・班の追加・名前の変更・削除 */
function UnitsDialog({
  department,
  units,
  users,
  onClose,
  onChanged,
}: {
  department: Department;
  units: Unit[];
  users: AdminUser[];
  onClose: () => void;
  onChanged: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [name, setName] = useState('');
  const [editing, setEditing] = useState<{ id: number; name: string } | null>(null);
  const memberCount = (unitId: number) =>
    users.filter((u) => u.roles.some((r) => r.unitId === unitId)).length;

  async function remove(unit: Unit) {
    const ok = await confirm({
      title: T.deleteUnitConfirm(unit.name),
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok)
      await run(() => unitApi.remove(unit.id), {
        success: T.unitDeletedToast,
        onSuccess: onChanged,
      });
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{TEXTS.common.divisionsOf(department.name)}</DialogTitle>
        </DialogHeader>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void run(() => unitApi.create(department.id, name), {
              success: T.unitAddedToast,
              onSuccess: () => {
                setName('');
                onChanged();
              },
            });
          }}
        >
          <Input
            required
            maxLength={50}
            placeholder={TEXTS.adminDepartments.newNamePlaceholder}
            aria-label={TEXTS.adminDepartments.newNamePlaceholder}
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="min-w-0 flex-1"
          />
          <Button type="submit" disabled={pending}>
            {TEXTS.common.add}
          </Button>
        </form>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        {units.length === 0 ? (
          <p className="text-muted-foreground py-4 text-center text-sm">{T.noUnits}</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {units.map((unit) => {
              const members = memberCount(unit.id);
              return (
                <li key={unit.id} className="p-3">
                  {editing?.id === unit.id ? (
                    <form
                      className="flex gap-2"
                      onSubmit={(e) => {
                        e.preventDefault();
                        void run(() => unitApi.rename(unit.id, editing.name), {
                          success: T.unitRenamedToast,
                          onSuccess: () => {
                            setEditing(null);
                            onChanged();
                          },
                        });
                      }}
                    >
                      <Input
                        autoFocus
                        required
                        maxLength={50}
                        aria-label={T.unitNameLabel}
                        value={editing.name}
                        onChange={(e) => setEditing({ id: unit.id, name: e.target.value })}
                        className="min-w-0 flex-1"
                      />
                      <Button type="submit" size="sm" disabled={pending}>
                        {TEXTS.common.save}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setEditing(null)}
                      >
                        {T.cancelButton}
                      </Button>
                    </form>
                  ) : (
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 flex-1 font-medium break-all">{unit.name}</span>
                      <span className="text-muted-foreground text-sm">
                        {T.memberCountLabel(members)}
                      </span>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setEditing({ id: unit.id, name: unit.name })}
                      >
                        {T.renameUnit}
                      </Button>
                      {/* 所属者がいる課・班は削除できないので、ボタンを出さない */}
                      {members === 0 && (
                        <Button
                          size="sm"
                          variant="destructive"
                          disabled={pending}
                          onClick={() => void remove(unit)}
                        >
                          {TEXTS.common.delete}
                        </Button>
                      )}
                    </div>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  );
}

export function AdminDepartments() {
  const { departments, units, users, slots } = useLoaderData<AdminDepartmentsData>();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [name, setName] = useState('');
  const [editing, setEditing] = useState<{ id: number; name: string } | null>(null);
  const [unitsOf, setUnitsOf] = useState<Department | null>(null);
  const refresh = () => void revalidate();
  const unitsIn = (departmentId: number) => units.filter((u) => u.departmentId === departmentId);

  async function remove(d: Department) {
    const ok = await confirm({
      title: T.deleteDepartmentConfirm(d.name),
      description: T.deleteDepartmentNote,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok)
      await run(() => departmentApi.remove(d.id), {
        success: T.departmentDeletedToast,
        onSuccess: refresh,
      });
  }

  return (
    <Page wide>
      <PageHeader
        title={T.departmentsTitle}
        intro={T.departmentsIntro}
        back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
      />
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void run(() => departmentApi.create(name), {
            success: T.departmentAddedToast,
            onSuccess: () => {
              setName('');
              refresh();
            },
          });
        }}
      >
        <Input
          required
          placeholder={T.newDepartmentPlaceholder}
          aria-label={T.newDepartmentPlaceholder}
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="min-w-0 flex-1 sm:max-w-xs"
        />
        <Button type="submit" disabled={pending}>
          {T.addDepartment}
        </Button>
      </form>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="bg-card rounded-lg border">
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead>{T.colDepartment}</TableHead>
              <TableHead>{T.colUnits}</TableHead>
              <TableHead>{T.colMembers}</TableHead>
              <TableHead>{T.colSlots}</TableHead>
              <TableHead />
            </TableRow>
          </TableHeader>
          <TableBody>
            {departments.map((d) => {
              const members = users.filter((u) =>
                u.roles.some((r) => r.departmentId === d.id),
              ).length;
              const slotCount = slots.filter((s) => s.departmentId === d.id).length;
              const blocked = members > 0 || slotCount > 0;
              return (
                <TableRow key={d.id}>
                  <TableCell data-primary>
                    {editing?.id === d.id ? (
                      <form
                        className="flex gap-2"
                        onSubmit={(e) => {
                          e.preventDefault();
                          void run(() => departmentApi.rename(d.id, editing.name), {
                            success: T.unitRenamedToast,
                            onSuccess: () => {
                              setEditing(null);
                              refresh();
                            },
                          });
                        }}
                      >
                        <Input
                          autoFocus
                          required
                          aria-label={T.departmentNameLabel}
                          value={editing.name}
                          onChange={(e) => setEditing({ id: d.id, name: e.target.value })}
                        />
                        <Button type="submit" size="sm" disabled={pending}>
                          {TEXTS.common.save}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => setEditing(null)}
                        >
                          {T.cancelButton}
                        </Button>
                      </form>
                    ) : (
                      d.name
                    )}
                  </TableCell>
                  <TableCell data-label={T.colUnits} className="whitespace-normal">
                    {unitsIn(d.id)
                      .map((u) => u.name)
                      .join('、') || TEXTS.common.none}
                  </TableCell>
                  <TableCell data-label={T.colMembers}>{T.memberCountLabel(members)}</TableCell>
                  <TableCell data-label={T.colSlots}>{T.slotCountLabel(slotCount)}</TableCell>
                  <TableCell data-actions className="space-x-2 text-right whitespace-nowrap">
                    <Button size="sm" variant="outline" onClick={() => setUnitsOf(d)}>
                      {T.colUnits}
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setEditing({ id: d.id, name: d.name })}
                    >
                      {T.renameUnit}
                    </Button>
                    {/* 所属者か枠がある部門は削除できないので、ボタンを出さない */}
                    {!blocked && (
                      <Button
                        size="sm"
                        variant="destructive"
                        disabled={pending}
                        onClick={() => void remove(d)}
                      >
                        {TEXTS.common.delete}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
      {unitsOf && (
        <UnitsDialog
          department={unitsOf}
          units={unitsIn(unitsOf.id)}
          users={users}
          onClose={() => setUnitsOf(null)}
          onChanged={refresh}
        />
      )}
    </Page>
  );
}
