import { PersonAvatar } from '@/components/PersonAvatar';
import { useMemo, useState } from 'react';
import { Link, useLoaderData, useNavigate, useRevalidator } from 'react-router';
import {
  adminApi,
  type ActivationData,
  CsvImportError,
  type AdminUser,
  type CsvError,
  type Department,
  type Unit,
  type UserImportRow,
} from '../api';
import { downloadText } from '../lib/ics';
import { ActionBar } from '@/components/ActionBar';
import { ActivationMark } from '@/components/activation';
import { FilterBar } from '@/components/FilterBar';
import { Empty, ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Input,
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
  Textarea,
} from '@kosensai/ui';
import { ListRow, MobileList } from '@/components/ListRow';
import {
  emptyUser,
  placeName,
  roleText,
  toHours,
  UserForm,
  type Role,
} from '@/components/UserForm';
import { GROUP_LABEL, type GroupCode } from '@/lib/groups';
import { useAction } from '@/lib/useAction';
import { useQueryParam } from '@/lib/useQueryParam';
import { PeopleByOrg } from './AdminPeopleByOrg';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminUsers;

export type AdminUsersData = {
  users: AdminUser[];
  departments: Department[];
  units: Unit[];
  activation: ActivationData;
};

function CsvDialog({
  open,
  onOpenChange,
  departments,
  units,
  onDone,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  departments: Department[];
  units: Unit[];
  onDone: () => void;
}) {
  const [csv, setCsv] = useState('');
  const [errors, setErrors] = useState<CsvError[]>([]);
  const [preview, setPreview] = useState<UserImportRow[] | null>(null);
  const { run, pending, error } = useAction();
  const place = (r: Role) => placeName(departments, units, r);

  const check = async () => {
    setErrors([]);
    setPreview(null);
    const res = await run(async () => {
      try {
        return await adminApi.importCsv(csv, true);
      } catch (e) {
        if (e instanceof CsvImportError) {
          setErrors(e.errors);
          return null;
        }
        throw e;
      }
    });
    if (res.ok && res.value && 'preview' in res.value) setPreview(res.value.preview);
  };
  const register = () =>
    run(() => adminApi.importCsv(csv, false), {
      success: T.registeredToast,
      onSuccess: (r) => {
        if (!('valid' in r)) {
          setCsv('');
          setPreview(null);
          onOpenChange(false);
          onDone();
        }
      },
    });

  // 取り込み用のひな形（部門名は実際の部門から作る）
  const template = () => {
    const a = departments[0]?.name ?? T.sampleDeptGeneral;
    const b = departments[1]?.name ?? T.sampleDeptStall;
    downloadText(
      'users-template.csv',
      '﻿email,name,is_admin,target_hours,max_hours,departments\r\n' +
        T.csvSampleTaro(a) +
        T.csvSampleHanako(a, b) +
        T.csvSampleJiro(a),
      'text/csv',
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-2xl"
        aria-describedby={undefined}
      >
        <DialogHeader>
          <DialogTitle>{T.csvBulkRegisterTitle}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={template}>
            {T.downloadTemplateButton}
          </Button>
          <Input
            type="file"
            accept=".csv,text/csv"
            className="max-w-xs"
            onChange={(e) => {
              setPreview(null);
              setErrors([]);
              void e.target.files?.[0]?.text().then(setCsv);
            }}
          />
        </div>
        <p className="text-muted-foreground text-xs">
          {T.columnsPrefix} <code>email,name,is_admin,target_hours,max_hours,departments</code>
          {T.departmentNotePart} <code>|</code> {T.separatorNotePart} <code>:no</code>
          {T.exampleOpen} <code>{T.exampleNoInput}</code>
          {T.csvExecSuffixNote} <code>:mgr</code>
          {T.exampleOpen} <code>{T.csvExampleMultiDept}</code>
          {T.csvPositionNote} <code>:mgr:</code> {T.csvExampleLead}{' '}
          <code>{T.csvExamplePosition}</code>）。
        </p>
        <Textarea
          rows={6}
          value={csv}
          placeholder={T.pasteOrPickFile}
          onChange={(e) => {
            setCsv(e.target.value);
            setPreview(null);
          }}
        />
        {error && <ErrorAlert>{error}</ErrorAlert>}
        {errors.length > 0 && (
          <Notice kind="error" title={T.errorCount(errors.length)}>
            <ul className="list-disc pl-5">
              {errors.map((e, i) => (
                <li key={i}>{T.errorLineMessage(e.line, e.message)}</li>
              ))}
            </ul>
          </Notice>
        )}
        {preview && (
          <div className="space-y-2">
            <Notice kind="info">{T.importableCount(preview.length)}</Notice>
            <div className="max-h-48 overflow-auto rounded border">
              <Table stack>
                <TableHeader>
                  <TableRow>
                    <TableHead>{T.colName}</TableHead>
                    <TableHead>{T.colEmail}</TableHead>
                    <TableHead>{T.colDept}</TableHead>
                    <TableHead>{T.colTargetHours}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {preview.map((u) => (
                    <TableRow key={u.email}>
                      <TableCell data-primary>
                        {u.name}
                        {u.isAdmin && <Badge className="ml-1">{T.adminBadge}</Badge>}
                      </TableCell>
                      <TableCell data-label={T.colEmail} className="break-all">
                        {u.email}
                      </TableCell>
                      <TableCell data-label={T.colDept} className="whitespace-normal">
                        {u.roles.map((r) => roleText(place(r), r)).join('、')}
                      </TableCell>
                      <TableCell data-label={T.colTargetHours}>
                        {toHours(u.targetMinutes) || '-'} / {toHours(u.maxMinutes) || '-'}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </div>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="outline" disabled={pending || !csv.trim()} onClick={() => void check()}>
            {T.reviewContents}
          </Button>
          <Button disabled={pending || !preview} onClick={() => void register()}>
            {preview ? T.registerCount(preview.length) : TEXTS.common.register}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

/** 部門で絞り込んでいるとき、選んだ人をまとめて、その部門の課・班に登録する */
function UnitAssign({
  deptId,
  deptName,
  units,
  picked,
  users,
  onDone,
}: {
  deptId: number;
  deptName: string;
  units: Unit[];
  picked: AdminUser[];
  users: AdminUser[];
  onDone: () => void;
}) {
  const [unit, setUnit] = useState('');
  const { run, pending, error } = useAction();
  const mine = picked.filter((u) => u.roles.some((r) => r.departmentId === deptId));
  const skipped = picked.length - mine.length;
  if (units.length === 0) return null;

  const apply = () =>
    run(
      async () => {
        const unitId = unit === 'none' ? null : Number(unit);
        // 1件ずつ保存する。途中で失敗しても、保存できた分は残る
        for (const u of mine) {
          const latest = users.find((x) => x.id === u.id) ?? u;
          await adminApi.updateUser(u.id, {
            ...latest,
            roles: latest.roles.map((r) => (r.departmentId === deptId ? { ...r, unitId } : r)),
          });
        }
      },
      { success: T.registeredCountToast(mine.length), onSuccess: onDone },
    );

  return (
    <div className="space-y-2 border-t pt-2">
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="grid grid-cols-[1fr_auto] gap-2">
        <Select value={unit} onValueChange={(v) => v !== null && setUnit(v)}>
          <SelectTrigger
            className="h-11 w-full sm:h-9"
            aria-label={TEXTS.common.divisionsOf(deptName)}
          >
            <SelectValue placeholder={TEXTS.common.divisionsOf(deptName)} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">{T.noUnitOption}</SelectItem>
            {units.map((x) => (
              <SelectItem key={x.id} value={String(x.id)}>
                {x.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button
          className="h-11 sm:h-9"
          disabled={pending || !unit || mine.length === 0}
          onClick={() => void apply()}
        >
          {pending ? T.registering : TEXTS.adminUsers.registerDepartment}
        </Button>
      </div>
      {skipped > 0 && (
        <p className="text-muted-foreground text-xs">{T.skippedOutsideDept(deptName, skipped)}</p>
      )}
    </div>
  );
}

/** 所属の絞り込み（?group=）。高実は部門の所属が1つ以上ある人、執行部・放送部は付いている人 */
const GROUP_FILTERS: GroupCode[] = ['committee', 'executive', 'broadcast'];
const isGroupFilter = (v: string | null): v is GroupCode => GROUP_FILTERS.some((g) => g === v);
const inGroup = (u: AdminUser, g: GroupCode) =>
  g === 'committee' ? u.roles.length > 0 : u.groups.some((x) => x.code === g);
/** 一覧に出す所属（高実・執行部・放送部。役職があれば（）で付ける）。なければ空 */
const groupsText = (u: AdminUser) =>
  [
    u.roles.length > 0 ? TEXTS.groupLabel.committeeShort : null,
    ...u.groups.map((g) =>
      g.title ? `${GROUP_LABEL[g.code]}（${g.title}）` : GROUP_LABEL[g.code],
    ),
  ]
    .filter(Boolean)
    .join(T.listSeparator);

/** 一覧と団体ごとの切り替え（?view=org） */
function ViewSwitch({
  view,
  setView,
}: {
  view: string | null;
  setView: (v: string | null) => void;
}) {
  const byOrg = view === 'org';
  return (
    <div className="inline-flex gap-1" role="group" aria-label={TEXTS.common.show}>
      <Button
        size="sm"
        variant={byOrg ? 'outline' : 'secondary'}
        aria-pressed={!byOrg}
        onClick={() => setView(null)}
      >
        {T.viewList}
      </Button>
      <Button
        size="sm"
        variant={byOrg ? 'secondary' : 'outline'}
        aria-pressed={byOrg}
        onClick={() => setView('org')}
      >
        {T.viewByOrg}
      </Button>
    </div>
  );
}

export function AdminUsers() {
  const { users, departments, units, activation } = useLoaderData<AdminUsersData>();
  const activationOf = useMemo(
    () => new Map(activation.users.map((a) => [a.userId, a])),
    [activation.users],
  );
  const { revalidate } = useRevalidator();
  const [adding, setAdding] = useState(false);
  const navigate = useNavigate();
  const [csvOpen, setCsvOpen] = useState(false);
  // 課・班にまとめて登録するために選んだユーザー（課・班のある部門で絞り込んでいるときだけ選べる）
  const [picked, setPicked] = useState<Set<number>>(new Set());
  // 表示: 一覧（既定）か、団体ごと（?view=org）
  const [viewParam, setView] = useQueryParam('view');
  const [q, setQ] = useQueryParam('q');
  // IME変換中にURLを書き換えると入力が確定されてしまうため、入力欄は手元のstateで持ち、
  // 変換が終わってからURL(?q=)へ反映する
  const [searchText, setSearchText] = useState(q ?? '');
  const [deptParam, setDept] = useQueryParam('dept');
  // 有効・無効の絞り込み（?active=on・off。なければすべて）
  const [activeParam, setActive] = useQueryParam('active');
  // 所属の絞り込み（?group=committee・executive・broadcast。なければすべて）
  const [groupParam, setGroup] = useQueryParam('group');
  const groupFilter = isGroupFilter(groupParam) ? groupParam : null;
  const deptUnits = units.filter((x) => String(x.departmentId) === deptParam);
  const canPick = deptUnits.length > 0;
  const place = (r: Role) => placeName(departments, units, r);

  const shown = useMemo(() => {
    const query = (q ?? '').trim();
    const dept = deptParam ? Number(deptParam) : null;
    return users
      .filter((u) => !query || u.name.includes(query) || u.email.includes(query))
      .filter((u) => dept === null || u.roles.some((r) => r.departmentId === dept))
      .filter((u) => groupFilter === null || inGroup(u, groupFilter))
      .filter((u) => {
        if (activeParam !== 'on' && activeParam !== 'off') return true;
        return (activationOf.get(u.id)?.status === 'active') === (activeParam === 'on');
      })
      .sort((a, b) => a.name.localeCompare(b.name, 'ja', { numeric: true }));
  }, [users, q, deptParam, groupFilter, activeParam, activationOf]);

  const allPicked = shown.length > 0 && shown.every((u) => picked.has(u.id));
  const toggle = (id: number, on: boolean) =>
    setPicked((cur) => {
      const next = new Set(cur);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const toggleAll = (on: boolean) =>
    setPicked((cur) => {
      const next = new Set(cur);
      for (const u of shown) {
        if (on) next.add(u.id);
        else next.delete(u.id);
      }
      return next;
    });

  if (viewParam === 'org') {
    return (
      <Page wide>
        <PageHeader
          title={TEXTS.common.backUsers}
          actions={<ViewSwitch view={viewParam} setView={setView} />}
        />
        <PeopleByOrg />
      </Page>
    );
  }

  return (
    <Page wide>
      <PageHeader
        title={TEXTS.common.backUsers}
        intro={T.pageIntro}
        actions={
          <>
            <ViewSwitch view={viewParam} setView={setView} />
            <Button asChild variant="outline">
              <Link to="/admin/people/unused">{TEXTS.unusedPeople.title}</Link>
            </Button>
            <Button variant="outline" onClick={() => setCsvOpen(true)}>
              {T.csvBulkRegisterTitle}
            </Button>
            <Button onClick={() => setAdding(true)}>{T.addUser}</Button>
          </>
        }
      />

      <FilterBar count={T.countOfTotal(shown.length, users.length)}>
        <Input
          placeholder={TEXTS.common.searchByNameOrEmail}
          value={searchText}
          onChange={(e) => {
            setSearchText(e.target.value);
            if (!(e.nativeEvent as InputEvent).isComposing) setQ(e.target.value || null);
          }}
          onCompositionEnd={(e) => setQ(e.currentTarget.value || null)}
          className="col-span-2 sm:max-w-xs"
          aria-label={TEXTS.common.searchByNameOrEmail}
        />
        <Select
          value={deptParam ?? 'all'}
          onValueChange={(v) => {
            setPicked(new Set());
            setDept(v === 'all' ? null : v);
          }}
        >
          <SelectTrigger className="w-full sm:w-40" aria-label={T.filterDeptAria}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allDepts}</SelectItem>
            {departments.map((d) => (
              <SelectItem key={d.id} value={String(d.id)}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={groupFilter ?? 'all'}
          onValueChange={(v) => setGroup(v === 'all' ? null : v)}
        >
          <SelectTrigger className="w-full sm:w-44" aria-label={TEXTS.adminUsers.groupFilter}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{TEXTS.adminUsers.groupAll}</SelectItem>
            {GROUP_FILTERS.map((g) => (
              <SelectItem key={g} value={g}>
                {GROUP_LABEL[g]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={activeParam === 'on' || activeParam === 'off' ? activeParam : 'all'}
          onValueChange={(v) => setActive(v === 'all' ? null : v)}
        >
          <SelectTrigger className="w-full sm:w-44" aria-label={TEXTS.adminUsers.activationFilter}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{TEXTS.adminUsers.activationAll}</SelectItem>
            <SelectItem value="on">{TEXTS.common.enabled}</SelectItem>
            <SelectItem value="off">{TEXTS.common.disabled}</SelectItem>
          </SelectContent>
        </Select>
      </FilterBar>

      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{T.addUser}</DialogTitle>
          </DialogHeader>
          {adding && (
            <UserForm
              initial={emptyUser}
              departments={departments}
              units={units}
              // 作成したら、そのままその人の画面へ移る（続けてアクティベートできる）
              onSaved={(created) => {
                setAdding(false);
                void navigate(`/admin/people/${created.id}`);
              }}
              onCancel={() => setAdding(false)}
              save={(input) => adminApi.createUser(input)}
            />
          )}
        </DialogContent>
      </Dialog>
      <CsvDialog
        open={csvOpen}
        onOpenChange={setCsvOpen}
        departments={departments}
        units={units}
        onDone={() => void revalidate()}
      />

      {shown.length === 0 && <Empty>{TEXTS.common.noMatch}</Empty>}
      <MobileList>
        {shown.map((u) => (
          <ListRow
            key={u.id}
            title={u.name}
            badge={
              <>
                {u.isAdmin && <Badge variant="secondary">{T.adminBadge}</Badge>}
                {activationOf.get(u.id) && (
                  <ActivationMark status={activationOf.get(u.id)!.status} />
                )}
              </>
            }
            sub={[
              u.roles.map((r) => roleText(place(r), r)).join(T.listSeparator) || T.noDept,
              groupsText(u),
            ]
              .filter(Boolean)
              .join(' ／ ')}
            to={`/admin/people/${u.id}`}
            leading={
              <span className="flex items-center gap-3">
                {canPick && (
                  <Checkbox
                    checked={picked.has(u.id)}
                    onCheckedChange={(v) => toggle(u.id, v === true)}
                    aria-label={TEXTS.common.selectItem(u.name)}
                    className="size-5"
                  />
                )}
                <PersonAvatar personId={u.personId} name={u.name} />
              </span>
            }
            aside={
              <Button asChild size="sm" variant="ghost">
                <Link to={`/admin/people/${u.id}?tab=availability`}>{T.preferenceCol}</Link>
              </Button>
            }
          />
        ))}
      </MobileList>
      <div className="bg-card hidden rounded-lg border sm:block">
        <Table>
          <TableHeader>
            <TableRow>
              {canPick && (
                <TableHead className="w-10">
                  <Checkbox
                    checked={allPicked}
                    disabled={shown.length === 0}
                    onCheckedChange={(v) => toggleAll(v === true)}
                    aria-label={TEXTS.adminUsers.selectAllShown}
                  />
                </TableHead>
              )}
              <TableHead>{T.colName}</TableHead>
              <TableHead>{T.colEmail}</TableHead>
              <TableHead>{T.colDept}</TableHead>
              <TableHead>{T.affiliationCol}</TableHead>
              <TableHead>{T.colTargetHours}</TableHead>
              <TableHead>{TEXTS.activation.activate}</TableHead>
              <TableHead />
            </TableRow>
          </TableHeader>
          <TableBody>
            {shown.map((u) => (
              <TableRow key={u.id}>
                {canPick && (
                  <TableCell>
                    <Checkbox
                      checked={picked.has(u.id)}
                      onCheckedChange={(v) => toggle(u.id, v === true)}
                      aria-label={TEXTS.common.selectItem(u.name)}
                    />
                  </TableCell>
                )}
                <TableCell>
                  <span className="flex items-center gap-2">
                    <PersonAvatar personId={u.personId} name={u.name} />
                    <span>{u.name}</span>
                    {u.isAdmin && <Badge variant="secondary">{T.adminBadge}</Badge>}
                  </span>
                </TableCell>
                <TableCell>{u.email}</TableCell>
                <TableCell className="whitespace-normal">
                  {u.roles.map((r) => roleText(place(r), r)).join('、')}
                </TableCell>
                <TableCell data-label={T.affiliationCol} className="whitespace-normal">
                  {groupsText(u) || '-'}
                </TableCell>
                <TableCell>
                  {toHours(u.targetMinutes) || '-'} / {toHours(u.maxMinutes) || '-'}
                </TableCell>
                <TableCell>
                  {activationOf.get(u.id) && (
                    <ActivationMark status={activationOf.get(u.id)!.status} />
                  )}
                </TableCell>
                <TableCell className="space-x-2 text-right whitespace-nowrap">
                  <Button asChild size="sm" variant="outline">
                    <Link to={`/admin/people/${u.id}?tab=availability`}>{T.preferenceCol}</Link>
                  </Button>
                  <Button asChild size="sm" variant="outline">
                    <Link to={`/admin/people/${u.id}`}>{TEXTS.common.edit}</Link>
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {canPick && picked.size > 0 && (
        <ActionBar>
          <p className="text-sm font-medium tabular-nums">
            {TEXTS.adminUsers.selected(picked.size)}
          </p>
          <UnitAssign
            deptId={Number(deptParam)}
            deptName={departments.find((d) => String(d.id) === deptParam)?.name ?? ''}
            units={deptUnits}
            picked={users.filter((u) => picked.has(u.id))}
            users={users}
            onDone={() => {
              setPicked(new Set());
              void revalidate();
            }}
          />
        </ActionBar>
      )}
    </Page>
  );
}
