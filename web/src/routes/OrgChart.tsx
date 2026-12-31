import { PersonAvatar } from '@/components/PersonAvatar';
import { ErrorAlert, Page, PageHeader, Stat, Empty } from '@/components/Page';
import {
  Badge,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tabs,
  TabsList,
  TabsTrigger,
  Button,
} from '@kosensai/ui';
import { useAction } from '@/lib/useAction';
import { useQueryParam } from '@/lib/useQueryParam';
import {
  Briefcase,
  Building2,
  Check,
  ChevronDown,
  Crown,
  Pencil,
  ShieldCheck,
  UserRound,
  Users,
  X,
} from 'lucide-react';
import { Children, useState, type ReactNode } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import {
  orgApi,
  type DirectReport,
  type OrgChart as OrgChartDto,
  type OrgDepartment,
  type OrgMember,
} from '../api';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.orgChart;

/**
 * canEdit: 管理者なら、名前からユーザー管理へ移れ、代表者・副代表者・直属を設定できる
 * candidates: 代表者・副代表者・直属に選べる人（管理者だけに渡す）
 */
export type OrgChartData = {
  chart: OrgChartDto;
  canEdit: boolean;
  candidates: { id: number; name: string }[];
};

/** 1人分の表示。名前（管理者ならユーザー管理へのリンク）、幹部のポジション、兼務先 */
function PersonLine({ p, canEdit }: { p: OrgMember; canEdit: boolean }) {
  return (
    <>
      {canEdit ? (
        <Link
          to={`/admin/people/${p.id}`}
          className="hover:text-primary underline-offset-2 hover:underline"
        >
          {p.name}
        </Link>
      ) : (
        <span>{p.name}</span>
      )}
      {p.position && <Badge variant="outline">{p.position}</Badge>}
      {p.alsoIn.length > 0 && (
        <span className="text-muted-foreground text-xs">
          {TEXTS.orgChart.alsoIn(p.alsoIn.join(T.alsoInSeparator))}
        </span>
      )}
    </>
  );
}

/** 縦に長くならないよう、幹部は横に並べ（row）、一般役職はタイル状に並べる（tiles） */
const LAYOUT = {
  row: 'flex flex-wrap gap-x-4 gap-y-1',
  tiles: 'grid grid-cols-[repeat(auto-fill,minmax(7rem,1fr))] gap-1.5',
} as const;

function People({
  people,
  empty,
  canEdit,
  layout,
}: {
  people: OrgMember[];
  empty: string;
  canEdit: boolean;
  layout: keyof typeof LAYOUT;
}) {
  if (people.length === 0) return <p className="text-muted-foreground text-sm">{empty}</p>;
  return (
    <ul className={LAYOUT[layout]}>
      {people.map((p) => (
        <li
          key={p.id}
          className={`flex min-w-0 flex-wrap items-center gap-x-2 text-sm ${
            layout === 'tiles' ? 'rounded-md border px-2 py-1' : ''
          }`}
        >
          <PersonAvatar personId={p.personId} name={p.name} className="size-6" />
          <PersonLine p={p} canEdit={canEdit} />
        </li>
      ))}
    </ul>
  );
}

/** 幹部と一般役職を分けて出す */
function DepartmentCard({ d, canEdit }: { d: OrgDepartment; canEdit: boolean }) {
  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center justify-between gap-2 text-base">
          <span className="flex items-center gap-2">
            <Building2 className="text-muted-foreground size-4" aria-hidden />
            {d.name}
          </span>
          <span className="text-muted-foreground text-xs font-normal">
            {T.personCount(
              d.managers.length +
                d.members.length +
                (d.units ?? []).reduce((n, x) => n + x.managers.length + x.members.length, 0),
            )}
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4 px-4">
        <section aria-label={TEXTS.orgChart.managersOf(d.name)} className="space-y-2">
          <h3 className="flex flex-wrap items-center gap-2 text-sm font-medium">
            <ShieldCheck className="size-4" aria-hidden />
            {TEXTS.orgChart.managersCount(d.managers.length)}
          </h3>
          <People
            people={d.managers}
            empty={TEXTS.orgChart.noExecutive}
            canEdit={canEdit}
            layout="row"
          />
        </section>
        <section aria-label={TEXTS.orgChart.generalOf(d.name)} className="space-y-2 border-t pt-3">
          <h3 className="flex items-center gap-2 text-sm font-medium">
            <Users className="size-4" aria-hidden />
            {TEXTS.orgChart.generalCount(d.members.length)}
          </h3>
          <People people={d.members} empty={T.noGeneralRole} canEdit={canEdit} layout="tiles" />
        </section>
        {(d.units ?? []).map((x) => (
          <section
            key={x.id}
            aria-label={T.unitAriaLabel(d.name, x.name)}
            className="bg-muted/40 space-y-2 rounded-md border p-3"
          >
            <h3 className="flex items-center gap-2 text-sm font-medium">
              <Users className="size-4" aria-hidden />
              {x.name}（{x.managers.length + x.members.length}）
            </h3>
            {x.managers.length + x.members.length === 0 ? (
              <p className="text-muted-foreground text-sm">{TEXTS.orgChart.noMembers}</p>
            ) : (
              <>
                {x.managers.length > 0 && (
                  <People people={x.managers} empty="" canEdit={canEdit} layout="row" />
                )}
                {x.members.length > 0 && (
                  <People people={x.members} empty="" canEdit={canEdit} layout="tiles" />
                )}
              </>
            )}
          </section>
        ))}
      </CardContent>
    </Card>
  );
}

/** 階層図の1つの枠。子がいれば、右に枝分かれして並べる */
function TreeNode({ node, children }: { node: ReactNode; children?: ReactNode }) {
  return (
    <li>
      {node}
      {Children.toArray(children).length > 0 && <ul>{children}</ul>}
    </li>
  );
}

/** 所属者1人分。アイコンと名前 */
function MemberChip({ p, canEdit }: { p: OrgMember; canEdit: boolean }) {
  return (
    <li className="flex min-w-0 items-center gap-2 rounded-md border px-2 py-1.5 text-sm">
      <PersonAvatar personId={p.personId} name={p.name} />
      <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <PersonLine p={p} canEdit={canEdit} />
      </span>
    </li>
  );
}

/** 一般役職の1人分のタイル。幅をそろえて詰めて並べるため、名前は1行に収め、バッジ類は下の行に小さく出す */
function MemberTile({ p, canEdit }: { p: OrgMember; canEdit: boolean }) {
  const extra = p.position || p.alsoIn.length > 0;
  return (
    <li className="flex min-w-0 items-center gap-1.5 rounded-md border px-1.5 py-1 text-sm">
      <PersonAvatar personId={p.personId} name={p.name} className="size-6" />
      <span className="min-w-0 flex-1">
        <span className="block truncate" title={p.name}>
          {canEdit ? (
            <Link
              to={`/admin/people/${p.id}`}
              className="hover:text-primary underline-offset-2 hover:underline"
            >
              {p.name}
            </Link>
          ) : (
            p.name
          )}
        </span>
        {extra && (
          <span className="flex flex-wrap items-center gap-1 text-[0.65rem] leading-tight">
            {p.position && <Badge variant="outline">{p.position}</Badge>}
            {p.alsoIn.length > 0 && (
              <span className="text-muted-foreground">
                {TEXTS.orgChart.alsoIn(p.alsoIn.join(T.alsoInSeparator))}
              </span>
            )}
          </span>
        )}
      </span>
    </li>
  );
}

/** タイルの列数。人数が増えるほど列を増やし、ブロックが縦に伸びすぎないようにする（横:縦がおよそ2:1） */
const tileColumns = (n: number) => Math.min(6, Math.max(2, Math.ceil(Math.sqrt(n * 2))));

/** 組織の最上位のブロック。代表者を載せる */
function RootBlock({
  representative,
  canEdit,
}: {
  representative: OrgMember | null;
  canEdit: boolean;
}) {
  return (
    <div className="bg-card w-64 overflow-hidden rounded-lg border shadow-sm">
      <div className="bg-primary text-primary-foreground px-3 py-2 text-center font-medium">
        {T.rootName}
      </div>
      <div className="space-y-1.5 p-3">
        <h3 className="flex items-center gap-1.5 text-xs font-medium">
          <Crown className="size-3.5" aria-hidden />
          {T.leaderLabel}
        </h3>
        {representative ? (
          <ul>
            <MemberChip p={representative} canEdit={canEdit} />
          </ul>
        ) : (
          <p className="text-muted-foreground text-sm">{TEXTS.common.unset}</p>
        )}
      </div>
    </div>
  );
}

/** 代表者の下に置く、副代表者や直属（会計など）のブロック */
function LeaderGroupBlock({
  icon,
  label,
  people,
  canEdit,
}: {
  icon: ReactNode;
  label: string;
  people: OrgMember[];
  canEdit: boolean;
}) {
  return (
    <div className="bg-card w-64 overflow-hidden rounded-lg border shadow-sm">
      <div className="bg-muted flex items-center gap-1.5 border-b px-3 py-2 text-sm font-medium">
        {icon}
        {TEXTS.orgChart.groupCount(label, people.length)}
      </div>
      <ul className="space-y-1.5 p-3">
        {people.map((p) => (
          <MemberChip key={p.id} p={p} canEdit={canEdit} />
        ))}
      </ul>
    </div>
  );
}

const DeputyBlock = ({ deputies, canEdit }: { deputies: OrgMember[]; canEdit: boolean }) => (
  <LeaderGroupBlock
    icon={<UserRound className="size-4" aria-hidden />}
    label={TEXTS.orgChart.deputies}
    people={deputies}
    canEdit={canEdit}
  />
);

const DirectReportBlock = ({ people, canEdit }: { people: OrgMember[]; canEdit: boolean }) => (
  <LeaderGroupBlock
    icon={<Briefcase className="size-4" aria-hidden />}
    label={TEXTS.orgChart.directReports}
    people={people}
    canEdit={canEdit}
  />
);

const NONE = 'none';

/** 管理者向け: 代表者と、その下の副代表者・直属（会計など）を選ぶ。選ぶとすぐ保存する */
function LeadershipPicker({
  representative,
  deputies,
  directReports,
  candidates,
}: {
  representative: OrgMember | null;
  deputies: OrgMember[];
  directReports: OrgMember[];
  candidates: OrgChartData['candidates'];
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  // 直属に追加するときの役目（会計など）。追加したら空に戻す
  const [title, setTitle] = useState('');
  const byName = (a: { name: string }, b: { name: string }) =>
    a.name.localeCompare(b.name, 'ja', { numeric: true });
  const sorted = [...candidates].sort(byName);
  const deputyIds = deputies.map((d) => d.id);
  const direct: DirectReport[] = directReports.map((d) => ({ userId: d.id, title: d.position }));
  const save = (
    repId: number | null,
    ids: number[],
    reports: DirectReport[],
    success: string,
    onSuccess?: () => void,
  ) =>
    run(() => orgApi.setLeadership(repId, ids, reports), {
      success,
      onSuccess: () => {
        onSuccess?.();
        void revalidate();
      },
    });
  // 代表者・副代表者・直属のどれでもない人
  const addable = sorted.filter(
    (u) =>
      u.id !== representative?.id &&
      !deputyIds.includes(u.id) &&
      !direct.some((r) => r.userId === u.id),
  );

  return (
    <div className="bg-card space-y-3 rounded-lg border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="w-16 text-sm font-medium">{T.leaderLabel}</span>
        <Select
          value={representative ? String(representative.id) : NONE}
          disabled={pending}
          onValueChange={(v) => {
            const id = v === NONE ? null : Number(v);
            // 代表者を外すと副代表者・直属も外れる。副代表者・直属だった人を代表者にしたら、そこからは外す
            void save(
              id,
              id === null ? [] : deputyIds.filter((d) => d !== id),
              id === null ? [] : direct.filter((r) => r.userId !== id),
              id === null ? T.leaderRemoved : T.leaderSet,
            );
          }}
        >
          <SelectTrigger className="w-full sm:w-72" aria-label={T.leaderLabel}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NONE}>{TEXTS.common.unset}</SelectItem>
            {sorted.map((u) => (
              <SelectItem key={u.id} value={String(u.id)}>
                {u.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-wrap items-start gap-2">
        <span className="w-16 pt-1.5 text-sm font-medium">{T.deputies}</span>
        <div className="flex flex-1 flex-wrap items-center gap-2">
          {deputies.map((d) => (
            <span
              key={d.id}
              className="inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-3 text-sm"
            >
              {d.name}
              <Button
                type="button"
                aria-label={TEXTS.orgChart.removeDeputy(d.name)}
                disabled={pending}
                variant="ghost"
                size="icon-xs"
                className="text-muted-foreground"
                onClick={() =>
                  void save(
                    representative?.id ?? null,
                    deputyIds.filter((id) => id !== d.id),
                    direct,
                    T.deputyRemoved,
                  )
                }
              >
                <X className="size-3.5" aria-hidden />
              </Button>
            </span>
          ))}
          <Select
            // 選んだらすぐ保存して、選択は空に戻す（続けて追加できる）
            value=""
            disabled={pending || !representative || addable.length === 0}
            onValueChange={(v) =>
              void save(representative!.id, [...deputyIds, Number(v)], direct, T.deputyAdded)
            }
          >
            <SelectTrigger className="w-full sm:w-56" aria-label={TEXTS.orgChart.addDeputy}>
              <SelectValue
                placeholder={representative ? TEXTS.orgChart.addDeputy : T.setLeaderFirst}
              />
            </SelectTrigger>
            <SelectContent>
              {addable.map((u) => (
                <SelectItem key={u.id} value={String(u.id)}>
                  {u.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      <div className="flex flex-wrap items-start gap-2">
        <span className="w-16 pt-1.5 text-sm font-medium">{T.directReportLabel}</span>
        <div className="flex flex-1 flex-wrap items-center gap-2">
          {directReports.map((d) => (
            <span
              key={d.id}
              className="inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-3 text-sm"
            >
              {d.name}
              {d.position && <span className="text-muted-foreground text-xs">{d.position}</span>}
              <Button
                type="button"
                aria-label={TEXTS.orgChart.removeDirect(d.name)}
                disabled={pending}
                variant="ghost"
                size="icon-xs"
                className="text-muted-foreground"
                onClick={() =>
                  void save(
                    representative?.id ?? null,
                    deputyIds,
                    direct.filter((r) => r.userId !== d.id),
                    T.directReportRemoved,
                  )
                }
              >
                <X className="size-3.5" aria-hidden />
              </Button>
            </span>
          ))}
          <Input
            aria-label={TEXTS.orgChart.directRole}
            placeholder={T.rolePlaceholder}
            maxLength={50}
            value={title}
            disabled={pending || !representative}
            onChange={(e) => setTitle(e.target.value)}
            className="w-full sm:w-44"
          />
          <Select
            value=""
            disabled={pending || !representative || addable.length === 0}
            onValueChange={(v) =>
              void save(
                representative!.id,
                deputyIds,
                [...direct, { userId: Number(v), title: title.trim() || null }],
                T.directReportAdded,
                () => setTitle(''),
              )
            }
          >
            <SelectTrigger className="w-full sm:w-56" aria-label={TEXTS.orgChart.addDirect}>
              <SelectValue
                placeholder={representative ? TEXTS.orgChart.addDirect : T.setLeaderFirst}
              />
            </SelectTrigger>
            <SelectContent>
              {addable.map((u) => (
                <SelectItem key={u.id} value={String(u.id)}>
                  {u.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </div>
  );
}

/** 部門のブロック。見出しの下に、幹部と一般役職を分けて、所属者を中に入れる */
function DepartmentBlock({
  title,
  managers,
  members,
  canEdit,
  inUnits = 0,
  unit = false,
}: {
  title: string;
  managers: OrgMember[];
  members: OrgMember[];
  canEdit: boolean;
  /** 課・班の所属者の人数（部門の人数に足す。課・班の枠は、この枠の下に出す） */
  inUnits?: number;
  /** 課・班の枠（部門の下の枝）の場合 */
  unit?: boolean;
}) {
  const [open, setOpen] = useState(true);
  const total = managers.length + members.length;
  const group = (
    icon: ReactNode,
    heading: (n: number) => string,
    list: OrgMember[],
    note?: ReactNode,
  ) =>
    list.length > 0 && (
      <h3 className="flex items-center gap-1.5 text-xs font-medium">
        {icon}
        {heading(list.length)}
        {note}
      </h3>
    );
  return (
    // 幅は一般役職のタイルの列数で決まる（幹部の行は、その幅の中で折り返す）
    <div className="bg-card w-fit min-w-80 overflow-hidden rounded-lg border shadow-sm">
      <div
        className={`bg-muted flex items-center justify-between gap-2 px-3 py-2 ${open ? 'border-b' : ''}`}
      >
        <span className="flex items-center gap-2 font-medium">
          {unit ? (
            <Users className="text-muted-foreground size-4" aria-hidden />
          ) : (
            <Building2 className="text-muted-foreground size-4" aria-hidden />
          )}
          {title}
        </span>
        <span className="flex items-center gap-1">
          <span className="text-muted-foreground text-xs">
            {T.departmentTotal(total + inUnits)}
          </span>
          {total > 0 && (
            <Button
              type="button"
              aria-expanded={open}
              aria-label={T.toggleMembersAria(title, open ? T.collapse : TEXTS.common.open)}
              variant="ghost"
              size="icon-sm"
              className="text-muted-foreground -my-1 -mr-1.5"
              onClick={() => setOpen((v) => !v)}
            >
              <ChevronDown
                className={`size-4 transition-transform ${open ? '' : '-rotate-90'}`}
                aria-hidden
              />
            </Button>
          )}
        </span>
      </div>
      <div className={`space-y-3 p-3 ${open || total === 0 ? '' : 'hidden'}`}>
        {managers.length > 0 && (
          <div className="space-y-1.5">
            {group(
              <ShieldCheck className="size-3.5" aria-hidden />,
              TEXTS.orgChart.managersCount,
              managers,
              // <Badge variant="outline">対象外</Badge>,
            )}
            <ul className={`${LAYOUT.row} w-0 min-w-full`}>
              {managers.map((p) => (
                <MemberChip key={p.id} p={p} canEdit={canEdit} />
              ))}
            </ul>
          </div>
        )}
        {members.length > 0 && (
          <div className="space-y-1.5">
            {group(
              <Users className="size-3.5" aria-hidden />,
              TEXTS.orgChart.generalCount,
              members,
            )}
            <ul
              className="grid gap-1.5"
              style={{
                gridTemplateColumns: `repeat(${Math.min(tileColumns(members.length), members.length)}, 8rem)`,
              }}
            >
              {members.map((p) => (
                <MemberTile key={p.id} p={p} canEdit={canEdit} />
              ))}
            </ul>
          </div>
        )}
        {managers.length + members.length === 0 && inUnits === 0 && (
          <p className="text-muted-foreground text-sm">{TEXTS.orgChart.noMembers}</p>
        )}
      </div>
    </div>
  );
}

/** 横向きの階層図: 運営（代表者）→ 直属・副代表者 → 部門のブロック（所属者はブロックの中） */
function Hierarchy({
  representative,
  deputies,
  directReports,
  departments,
  unassigned,
  canEdit,
}: {
  representative: OrgMember | null;
  deputies: OrgMember[];
  directReports: OrgMember[];
  departments: OrgDepartment[];
  unassigned: OrgMember[];
  canEdit: boolean;
}) {
  const departmentNodes = [
    ...departments.map((d) => (
      <TreeNode
        key={d.id}
        node={
          <DepartmentBlock
            title={d.name}
            managers={d.managers}
            members={d.members}
            canEdit={canEdit}
            inUnits={(d.units ?? []).reduce((n, x) => n + x.managers.length + x.members.length, 0)}
          />
        }
      >
        {/* 課・班は、部門の下の枝 */}
        {(d.units ?? []).map((x) => (
          <TreeNode
            key={x.id}
            node={
              <DepartmentBlock
                unit
                title={x.name}
                managers={x.managers}
                members={x.members}
                canEdit={canEdit}
              />
            }
          />
        ))}
      </TreeNode>
    )),
    unassigned.length > 0 && (
      <TreeNode
        key="unassigned"
        node={
          <DepartmentBlock
            title={TEXTS.orgChart.unassigned}
            managers={[]}
            members={unassigned}
            canEdit={canEdit}
          />
        }
      />
    ),
  ];
  return (
    <div
      role="region"
      aria-label={TEXTS.orgChart.title}
      className="bg-card overflow-x-auto rounded-lg border p-4"
    >
      <ul className="org-tree min-w-max">
        <TreeNode node={<RootBlock representative={representative} canEdit={canEdit} />}>
          {/* 直属は、代表者のすぐ下（副代表者や部門とは別の枝） */}
          {directReports.length > 0 && (
            <TreeNode node={<DirectReportBlock people={directReports} canEdit={canEdit} />} />
          )}
          {deputies.length > 0 ? (
            <TreeNode node={<DeputyBlock deputies={deputies} canEdit={canEdit} />}>
              {departmentNodes}
            </TreeNode>
          ) : (
            departmentNodes
          )}
        </TreeNode>
      </ul>
    </div>
  );
}

export function OrgChart() {
  const {
    chart: { representative, deputies, directReports, departments, unassigned, totals },
    canEdit,
    candidates,
  } = useLoaderData<OrgChartData>();
  // 編集は、権限のある人だけが同じ画面で切り替える（?edit=1）
  const [editParam, setEdit] = useQueryParam('edit');
  const editable = canEdit && editParam !== null;
  const [viewParam, setView] = useQueryParam('view');
  const view = viewParam === 'cards' ? 'cards' : 'tree';
  const empty = departments.length === 0 && unassigned.length === 0;
  return (
    <Page wide full>
      <PageHeader
        title={T.orgTitle}
        actions={
          canEdit && (
            <Button
              variant={editable ? 'default' : 'outline'}
              onClick={() => setEdit(editable ? null : '1')}
            >
              {editable ? <Check aria-hidden /> : <Pencil aria-hidden />}
              {editable ? T.endOrgEdit : T.editLeaders}
            </Button>
          )
        }
      />

      <dl className="grid grid-cols-3 gap-2 sm:max-w-xl">
        <Stat label={TEXTS.common.everyone} value={totals.people} />
        <Stat label={T.executiveLabel} value={totals.managers} />
        <Stat label={T.generalRoleLabel} value={totals.general} />
      </dl>

      {editable && (
        <LeadershipPicker
          representative={representative}
          deputies={deputies}
          directReports={directReports}
          candidates={candidates}
        />
      )}

      {empty ? (
        <Empty>{TEXTS.orgChart.noDepartment}</Empty>
      ) : (
        <Tabs value={view} onValueChange={(v) => setView(v === 'cards' ? 'cards' : null)}>
          <TabsList>
            <TabsTrigger value="tree">{TEXTS.orgChart.horizontalChart}</TabsTrigger>
            <TabsTrigger value="cards">{TEXTS.orgChart.cardPerDepartment}</TabsTrigger>
          </TabsList>
        </Tabs>
      )}

      {!empty && view === 'tree' && (
        <>
          <p className="text-muted-foreground text-xs md:hidden">{T.scrollHint}</p>
          <Hierarchy
            representative={representative}
            deputies={deputies}
            directReports={directReports}
            departments={departments}
            unassigned={unassigned}
            canEdit={canEdit}
          />
        </>
      )}

      {!empty && view === 'cards' && (
        <>
          <div className="space-y-3">
            {/* 組織の最上位（代表者）から、各部門へ */}
            <div className="flex flex-col items-center">
              <RootBlock representative={representative} canEdit={canEdit} />
              <div className="bg-border h-6 w-px" aria-hidden />
              {directReports.length + deputies.length > 0 && (
                <>
                  <div className="flex flex-wrap justify-center gap-3">
                    {directReports.length > 0 && (
                      <DirectReportBlock people={directReports} canEdit={canEdit} />
                    )}
                    {deputies.length > 0 && <DeputyBlock deputies={deputies} canEdit={canEdit} />}
                  </div>
                  <div className="bg-border h-6 w-px" aria-hidden />
                </>
              )}
            </div>
            <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
              {departments.map((d) => (
                <DepartmentCard key={d.id} d={d} canEdit={canEdit} />
              ))}
            </div>
          </div>
          {unassigned.length > 0 && (
            <Card className="gap-3 py-4">
              <CardHeader className="px-4">
                <CardTitle className="text-base">
                  {TEXTS.orgChart.groupCount(TEXTS.orgChart.unassigned, unassigned.length)}
                </CardTitle>
              </CardHeader>
              <CardContent className="px-4">
                <People people={unassigned} empty="" canEdit={canEdit} layout="tiles" />
              </CardContent>
            </Card>
          )}
        </>
      )}
    </Page>
  );
}
