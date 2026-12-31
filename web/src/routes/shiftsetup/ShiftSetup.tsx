import { ChevronRight, Plus, Trash2 } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link, useLoaderData, useNavigate, useRevalidator } from 'react-router';
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  EmptyState,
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
import {
  slotApi,
  type AdminUser,
  type Department,
  type Post,
  type ScopesData,
  type Slot,
} from '../../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { Page, PageHeader } from '@/components/Page';
import { dateKey, hm, md } from '@/lib/datetime';
import { postDepartments, timeAxis } from '@/lib/shiftBoard';
import { useDeptId } from '@/lib/useDeptId';
import { useSetQueryParams } from '@/lib/useQueryParam';
import {
  departmentTarget,
  EventDaysForm,
  PeriodForm,
  periodText,
  PhaseBadge,
  ScopeDialog,
  scopeDifference,
} from './scope';
import { GeneratorForm } from './slots';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftsetupShiftSetup;

export type ShiftSetupData = {
  departments: Department[];
  posts: Post[];
  slots: Slot[];
  users: AdminUser[];
  scopes: ScopesData;
  /** 対象日以外にあるため、割り当て・希望入力に使われない枠 */
  excludedSlotIds: number[];
  /** ログイン中の管理者。自分の部門を最初に開く */
  meId?: number;
};

/** 入れる人と合同の部門 */
function whoText(post: Post, departments: Department[]) {
  const shared = departments.filter(
    (d) => d.id !== post.departmentId && post.sharedDepartmentIds.includes(d.id),
  );
  const who = post.restricted
    ? TEXTS.shiftSetup.limitedTo(post.memberIds.length)
    : TEXTS.shiftSetup.anyone;
  return shared.length > 0
    ? T.jointWithText(who, shared.map((d) => d.name).join(T.separatorDot))
    : who;
}
const range = (list: number[]) => {
  const [a, b] = [Math.min(...list), Math.max(...list)];
  return a === b ? T.personCount(a) : T.personRange(a, b);
};

/** 1日の枠の並び。帯は目安なので、同じ内容を文字でも出す */
function SlotStrip({ day, slots, axis }: { day: string; slots: Slot[]; axis: Slot[] }) {
  const time = timeAxis(axis);
  const first = slots[0]!;
  const last = slots.reduce((a, b) => (b.endsAt > a.endsAt ? b : a));
  // 日が違っても同じ時刻の位置に置けるよう、軸の日にずらす
  const shift = (iso: string) => {
    const [h, m] = hm(iso).split(':').map(Number);
    const d = new Date(axis[0]!.startsAt);
    d.setHours(h!, m, 0, 0);
    return d.getTime();
  };
  return (
    <div>
      <p className="text-xs tabular-nums">
        <span className="font-medium">{md(day)}</span> {hm(first.startsAt)}–{hm(last.endsAt)}
        {T.separatorDot}
        {slots.length}
        {T.slotsLabel}
      </p>
      <div className="bg-muted relative mt-0.5 h-2 rounded-sm" aria-hidden>
        {time &&
          slots.map((s) => {
            const start = shift(s.startsAt);
            const length = Date.parse(s.endsAt) - Date.parse(s.startsAt);
            return (
              <span
                key={s.id}
                className="bg-primary/60 border-card absolute inset-y-0 rounded-sm border-x"
                style={time.pos(start, start + length)}
              />
            );
          })}
      </div>
    </div>
  );
}

/** シフトの準備（SPEC-22 §4-5）。日程・受付期間・持ち場・枠を1画面でそろえる */
export function ShiftSetup() {
  const { departments, posts, slots, users, scopes, excludedSlotIds, meId } =
    useLoaderData<ShiftSetupData>();
  const own = users.find((u) => u.id === meId)?.roles[0]?.departmentId;
  const deptId = useDeptId(departments, own);
  const dept = departments.find((d) => d.id === deptId);
  const setQuery = useSetQueryParams();
  const navigate = useNavigate();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const [dialog, setDialog] = useState<'days' | 'period' | 'department' | 'generate' | null>(null);
  const close = () => setDialog(null);
  const saved = () => {
    close();
    void revalidate();
  };

  const excluded = useMemo(() => new Set(excludedSlotIds), [excludedSlotIds]);
  // 合同の部門の持ち場も一覧に出す
  const deptPosts = posts.filter((p) => postDepartments(p).includes(deptId));
  const ownPosts = deptPosts.filter((p) => p.departmentId === deptId);
  const ownSlots = slots.filter((s) => s.departmentId === deptId);
  const rows = useMemo(
    () =>
      deptPosts.map((post) => {
        const list = slots
          .filter((s) => s.postId === post.id)
          .sort((a, b) => a.startsAt.localeCompare(b.startsAt));
        const days = [...new Set(list.map((s) => dateKey(s.startsAt)))];
        return {
          post,
          list,
          days: days.map((day) => ({
            day,
            slots: list.filter((s) => dateKey(s.startsAt) === day),
          })),
          off: list.filter((s) => excluded.has(s.id)).length,
          difference: scopeDifference(scopes, 'post', post.id),
        };
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- deptPosts は posts と deptId で決まる
    [posts, deptId, slots, excluded, scopes],
  );
  const deptDifference = scopeDifference(scopes, 'department', deptId);
  const same = deptDifference ? T.sameAsDepartment : TEXTS.shiftSetup.sameAsAll;
  // 帯の時間の幅は、部門の全部の枠に合わせる（日をまたいで時刻で比べられるように1日にそろえる）
  const axis = useMemo(() => {
    const all = rows.flatMap((r) => r.list);
    if (all.length === 0) return [];
    const by = (f: (s: Slot) => string, sign: number) =>
      all.reduce((a, b) => (hm(f(b)).localeCompare(hm(f(a))) * sign > 0 ? b : a));
    const day = dateKey(all[0]!.startsAt);
    const first = by((s) => s.startsAt, -1);
    const last = by((s) => s.endsAt, 1);
    return [
      {
        ...first,
        startsAt: new Date(`${day}T${hm(first.startsAt)}`).toISOString(),
        endsAt: new Date(`${day}T${hm(last.endsAt)}`).toISOString(),
      },
    ];
  }, [rows]);

  async function removeAll() {
    const ok = await confirm({
      title: T.deleteAllSlotsTitle(dept?.name ?? ''),
      description: T.deleteAllSlotsBody(ownSlots.length),
      confirmLabel: TEXTS.shiftSetup.deleteAll,
      destructive: true,
    });
    if (!ok) return;
    try {
      const { deleted } = await slotApi.removeAll(deptId);
      toast.success(T.allSlotsDeletedToast(deleted));
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e));
    }
    void revalidate();
  }
  const link = (p: Post) => `/admin/shifts/setup/posts/${p.id}?dept=${deptId}`;
  const reception = (r: (typeof rows)[number]) => r.difference ?? same;
  const offText = (n: number) =>
    n > 0 && <span className="text-destructive text-xs">{TEXTS.shiftSetup.offDaySlots(n)}</span>;

  return (
    <Page wide>
      <PageHeader
        title={T.setupTitle}
        intro={T.setupIntro}
        back={{ to: '/admin/shifts', label: TEXTS.shiftNav.back }}
      />
      <dl className="bg-card divide-y rounded-lg border text-sm">
        <Setting label={TEXTS.shiftSetup.days} onEdit={() => setDialog('days')}>
          {scopes.eventDays.length > 0
            ? scopes.eventDays.map(md).join(T.separatorDot)
            : TEXTS.common.unset}
          {!scopes.eventDaysSaved && scopes.eventDays.length > 0 && T.tentativeFromSlots}
        </Setting>
        <Setting label={T.requestAcceptance} onEdit={() => setDialog('period')}>
          <PhaseBadge period={scopes.global} /> {periodText(scopes.global)}
        </Setting>
      </dl>

      <div className="flex flex-wrap items-center gap-2">
        <Select value={String(deptId)} onValueChange={(v) => v !== null && setQuery({ dept: v })}>
          <SelectTrigger className="w-full sm:w-56" aria-label={T.departmentLabel}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {departments.map((d) => (
              <SelectItem key={d.id} value={String(d.id)}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="grid flex-1 grid-cols-2 gap-2 sm:flex sm:justify-end">
          <Button
            variant="outline"
            disabled={ownPosts.length === 0}
            onClick={() => setDialog(scopes.eventDays.length > 0 ? 'generate' : 'days')}
          >
            {TEXTS.shiftSetup.createSlotsTogether}
          </Button>
          <Button asChild>
            <Link to={`/admin/shifts/setup/posts/new?dept=${deptId}`}>
              <Plus aria-hidden />
              {T.postButtonLabel}
            </Link>
          </Button>
        </div>
      </div>

      {dept && (
        <dl className="bg-card rounded-lg border text-sm">
          <Setting
            label={TEXTS.shiftSetup.receptionOf(dept.name)}
            onEdit={() => setDialog('department')}
          >
            {deptDifference ?? TEXTS.shiftSetup.sameAsAll}
          </Setting>
        </dl>
      )}

      {rows.length === 0 ? (
        <EmptyState title={T.noPostsTitle} />
      ) : (
        <>
          <ul className="bg-card divide-y rounded-lg border sm:hidden">
            {rows.map((r) => (
              <li key={r.post.id}>
                <Link to={link(r.post)} className="flex min-h-14 items-center gap-2 px-3 py-2.5">
                  <span className="min-w-0 flex-1 space-y-1.5">
                    <span className="block font-medium">{r.post.name}</span>
                    <span className="text-muted-foreground block text-xs">
                      {whoText(r.post, departments)}
                      {r.list.length > 0 &&
                        T.requiredRangeLine(range(r.list.map((s) => s.minPeople)))}
                      {r.difference && T.acceptanceLine(r.difference)}
                    </span>
                    {r.days.map((d) => (
                      <SlotStrip key={d.day} {...d} axis={axis} />
                    ))}
                    {r.list.length === 0 && (
                      <span className="text-destructive block text-xs">{T.noSlotsLabel}</span>
                    )}
                    {offText(r.off)}
                  </span>
                  <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                </Link>
              </li>
            ))}
          </ul>
          <div className="bg-card hidden rounded-lg border sm:block">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{T.postButtonLabel}</TableHead>
                  <TableHead>{T.eligibleHeader}</TableHead>
                  <TableHead className="w-2/5">{TEXTS.shiftPost.slot}</TableHead>
                  <TableHead>{T.requiredHeader}</TableHead>
                  <TableHead>{T.acceptanceHeader}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((r) => (
                  <TableRow
                    key={r.post.id}
                    className="cursor-pointer"
                    onClick={() => void navigate(link(r.post))}
                  >
                    <TableCell className="font-medium">
                      <Link
                        to={link(r.post)}
                        className="underline-offset-4 hover:underline"
                        onClick={(e) => e.stopPropagation()}
                      >
                        {r.post.name}
                      </Link>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      {whoText(r.post, departments)}
                    </TableCell>
                    <TableCell>
                      <div className="space-y-1.5">
                        {r.days.map((d) => (
                          <SlotStrip key={d.day} {...d} axis={axis} />
                        ))}
                        {r.list.length === 0 && (
                          <span className="text-destructive">{TEXTS.common.none}</span>
                        )}
                        {offText(r.off)}
                      </div>
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {r.list.length > 0 ? range(r.list.map((s) => s.minPeople)) : '—'}
                    </TableCell>
                    <TableCell className="whitespace-normal">{reception(r)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </>
      )}
      {ownSlots.length > 0 && (
        <Button
          variant="outline"
          className="text-destructive w-full sm:w-fit"
          onClick={() => void removeAll()}
        >
          <Trash2 aria-hidden />
          {TEXTS.shiftSetup.deleteAllSlots}
        </Button>
      )}

      <ScopeDialog
        target={dialog === 'department' && dept ? departmentTarget(scopes, dept) : null}
        data={scopes}
        onClose={close}
        onSaved={saved}
      />
      <Dialog
        open={dialog === 'days' || dialog === 'period' || dialog === 'generate'}
        onOpenChange={(o) => !o && close()}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>
              {dialog === 'days'
                ? T.scheduleDialogTitle
                : dialog === 'period'
                  ? T.requestAcceptance
                  : TEXTS.shiftSetup.createSlotsTogether}
            </DialogTitle>
          </DialogHeader>
          {dialog === 'days' && (
            <EventDaysForm days={scopes.eventDays} onClose={close} onSaved={saved} />
          )}
          {dialog === 'period' && (
            <PeriodForm period={scopes.global} onClose={close} onSaved={saved} />
          )}
          {dialog === 'generate' && (
            <GeneratorForm posts={ownPosts} days={scopes.eventDays} onDone={saved} />
          )}
        </DialogContent>
      </Dialog>
    </Page>
  );
}

/** 設定の1行（名前・今の内容・変更） */
export function Setting({
  label,
  children,
  onEdit,
}: {
  label: string;
  children: React.ReactNode;
  onEdit: () => void;
}) {
  return (
    <div className="flex items-center gap-3 py-1.5 pr-1.5 pl-3">
      <div className="min-w-0 flex-1 sm:flex sm:items-center sm:gap-4">
        <dt className="text-muted-foreground shrink-0 text-xs sm:w-32 sm:text-sm">{label}</dt>
        <dd>{children}</dd>
      </div>
      <Button variant="ghost" aria-label={TEXTS.shiftSetup.changeFor(label)} onClick={onEdit}>
        {TEXTS.common.change}
      </Button>
    </div>
  );
}
