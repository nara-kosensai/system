import { Bell, Copy } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useLoaderData } from 'react-router';
import {
  Badge,
  Button,
  Checkbox,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tabs,
  TabsList,
  TabsTrigger,
  toast,
} from '@kosensai/ui';
import {
  remindAvailability,
  type AdminUser,
  type BoardData,
  type Department,
  type InputStatus,
  type Post,
  type ScopesData,
  type Slot,
} from '../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { ListRow } from '@/components/ListRow';
import { requestCount, ShiftMoreMenu, ShiftTabs } from '@/components/ShiftNav';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import { fmtDateTime, mdRange } from '@/lib/datetime';
import { createBoard } from '@/lib/shiftBoard';
import { slotSupply } from '@/lib/slotSupply';
import { useAction } from '@/lib/useAction';
import { useDeptId } from '@/lib/useDeptId';
import { useQueryParam } from '@/lib/useQueryParam';
import { periodText, PhaseBadge } from './shiftsetup/scope';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftRequests;

export type ShiftRequestsData = {
  status: InputStatus[];
  users: AdminUser[];
  departments: Department[];
  posts: Post[];
  slots: Slot[];
  scopes: ScopesData;
  board: BoardData;
  /** ログイン中の管理者。自分の部門を最初に開く */
  meId?: number;
};

/** 希望の状況（SPEC-22 §4-5）。出した人数、まだの人、足りなくなりやすい枠を見る */
export function ShiftRequests() {
  const { status, users, departments, posts, slots, scopes, board, meId } =
    useLoaderData<ShiftRequestsData>();
  const own = users.find((u) => u.id === meId)?.roles[0]?.departmentId;
  const lastDept = useDeptId(departments, own);
  const [deptParam, setDept] = useQueryParam('dept');
  const [showParam, setShow] = useQueryParam('show');
  const [allSlots, setAllSlots] = useState(false);
  const { run, pending } = useAction();
  const confirm = useConfirm();
  const dept = deptParam === 'all' ? null : lastDept;
  const period =
    dept === null
      ? scopes.global
      : (scopes.departments.find((d) => d.id === dept) ?? scopes.global);

  // 部門を選んだら、その部門で希望が必要な人だけを数える
  const needs = new Set(
    users
      .filter((u) =>
        u.roles.some((r) => r.requiresAvailability && (dept === null || r.departmentId === dept)),
      )
      .map((u) => u.id),
  );
  const required = status.filter((s) => s.required && needs.has(s.userId));
  const missing = required.filter((s) => !s.submittedAt);
  const submitted = required.filter((s) => s.submittedAt);
  const show = showParam === 'submitted' ? 'submitted' : 'missing';
  const people = show === 'missing' ? missing : submitted;

  const supply = useMemo(() => {
    const excluded = new Set(board.excludedSlotIds);
    const target = slots.filter((s) => !excluded.has(s.id));
    const model = createBoard({ ...board, slots: target, posts, users });
    const waiting = new Set(
      status.filter((s) => s.required && !s.submittedAt).map((s) => s.userId),
    );
    return slotSupply(
      model,
      target.filter((s) => dept === null || model.inDepartment(s, dept)),
      waiting,
    );
  }, [board, slots, posts, users, status, dept]);
  const tight = supply.filter((s) => s.tight);
  const shownSlots = allSlots ? supply : tight;

  // 名前とメールを1行ずつ（そのまま Teams などに貼れる形）
  async function copy() {
    try {
      await navigator.clipboard.writeText(missing.map((s) => `${s.name} <${s.email}>`).join('\n'));
      toast.success(T.copiedPeopleToast(missing.length));
    } catch {
      toast.error(T.copyFailedToast);
    }
  }
  async function remind() {
    const ok = await confirm({
      title: TEXTS.shiftRequests.remindTitle(missing.length),
      description: T.remindOnlyOpenNote,
      confirmLabel: TEXTS.common.notifications,
    });
    if (!ok) return;
    await run(() => remindAvailability(dept), {
      onSuccess: ({ sent }) => {
        if (sent > 0) toast.success(T.remindSentToast(sent));
        else toast.error(T.noOpenPeopleError);
      },
    });
  }

  return (
    <Page wide>
      <PageHeader title={T.requestsTitle} intro={T.requestsIntro} actions={<ShiftMoreMenu />} />
      <ShiftTabs current="requests" requests={requestCount(status)} />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Select value={dept === null ? 'all' : String(dept)} onValueChange={(v) => setDept(v)}>
          <SelectTrigger className="w-full sm:w-56" aria-label={T.departmentLabel}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allDepartments}</SelectItem>
            {departments.map((d) => (
              <SelectItem key={d.id} value={String(d.id)}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-sm">
          <PhaseBadge period={period} /> {periodText(period)}
        </p>
      </div>

      <Section
        title={TEXTS.common.submit}
        aside={
          <span className="tabular-nums">
            {T.submittedRatio(submitted.length, required.length)}
          </span>
        }
      >
        <Tabs value={show} onValueChange={(v) => setShow(v === 'submitted' ? v : null)}>
          <TabsList className="w-full sm:w-fit" aria-label={TEXTS.common.show}>
            <TabsTrigger value="missing">{T.notSubmittedTab(missing.length)}</TabsTrigger>
            <TabsTrigger value="submitted">
              {TEXTS.shiftRequests.submittedTab(submitted.length)}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        {show === 'missing' && missing.length > 0 && (
          <div className="grid grid-cols-2 gap-2 sm:flex">
            <Button disabled={pending} onClick={() => void remind()}>
              <Bell aria-hidden />
              {TEXTS.shiftRequests.notifyTogether}
            </Button>
            <Button variant="outline" onClick={() => void copy()}>
              <Copy aria-hidden />
              {T.copyContactsButton}
            </Button>
          </div>
        )}
        {people.length === 0 ? (
          <Empty>
            {show === 'missing' && required.length > 0 ? T.allSubmittedEmpty : TEXTS.common.noMatch}
          </Empty>
        ) : (
          <ul className="bg-card divide-y rounded-lg border sm:grid sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-3">
            {people.map((s) => (
              // 押すと代理の入力へ
              <ListRow
                key={s.userId}
                title={s.name}
                sub={s.submittedAt ? fmtDateTime(s.submittedAt) : s.email}
                to={`/admin/people/${s.userId}?tab=availability`}
              />
            ))}
          </ul>
        )}
      </Section>

      <Section
        title={T.shortageSlotsTitle}
        aside={<span className="tabular-nums">{T.slotCountAside(tight.length)}</span>}
      >
        {supply.length > 0 && (
          <Label className="min-h-11 w-fit font-normal sm:min-h-9">
            <Checkbox checked={allSlots} onCheckedChange={(v) => setAllSlots(v === true)} />
            {T.allSlotsLabel}
          </Label>
        )}
        {shownSlots.length === 0 ? (
          <Empty>{supply.length === 0 ? T.noSlotsEmpty : TEXTS.common.noMatch}</Empty>
        ) : (
          <ul className="bg-card divide-y rounded-lg border">
            {shownSlots.map(({ slot, able, waiting, tight, short }) => (
              <li
                key={slot.id}
                className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2.5 text-sm"
              >
                <span className="min-w-0 flex-1 basis-full sm:basis-0">
                  <span className="font-medium">
                    {posts.find((p) => p.id === slot.postId)?.name}
                  </span>
                  <span className="text-muted-foreground ml-2 tabular-nums">
                    {mdRange(slot.startsAt, slot.endsAt)}
                  </span>
                </span>
                <span className="tabular-nums">
                  {T.eligiblePrefix} <b>{able}</b>
                  {T.requiredMiddle} <b>{slot.minPeople}</b>
                  {T.personSuffix}
                  {waiting > 0 && (
                    <span className="text-muted-foreground ml-1 text-xs">
                      {T.waitingNote(waiting)}
                    </span>
                  )}
                </span>
                {tight && (
                  <Badge variant={short ? 'destructive' : 'warning'} className="ml-auto sm:ml-0">
                    {short ? T.shortageBadge : TEXTS.shiftRequests.fewer}
                  </Badge>
                )}
              </li>
            ))}
          </ul>
        )}
      </Section>
    </Page>
  );
}
