import { ChevronRight, RefreshCw, Undo2, XIcon } from 'lucide-react';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { useLoaderData } from 'react-router';
import {
  Badge,
  Button,
  Checkbox,
  EmptyState,
  IconButton,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  Tabs,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import type { AdminUser, BoardData, Department, InputStatus, Post, Slot } from '../../api';
import { ActionBar } from '@/components/ActionBar';
import { requestCount, ShiftMoreMenu, ShiftTabs } from '@/components/ShiftNav';
import { Page, PageHeader } from '@/components/Page';
import type { BoardOp } from '@/lib/boardOps';
import { dateKey, md, mdRange } from '@/lib/datetime';
import { peopleCount, publicationChanges } from '@/lib/publication';
import {
  createBoard,
  newlyWarned,
  nextShortage,
  postDepartments,
  shortNames,
} from '@/lib/shiftBoard';
import { useBoardState } from '@/lib/useBoardState';
import { useDeptId } from '@/lib/useDeptId';
import { useIsDesktop } from '@/lib/useIsDesktop';
import { useQueryParam, useSetQueryParams } from '@/lib/useQueryParam';
import { AutoPanel, PersonPanel, PublishPanel, ShortagePanel, SlotPanel } from './panels';
import { useAutoRun } from './useAutoRun';
import { PeopleTable, PostTable, SlotList, type TableProps } from './tables';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftboardShiftBoard;

export type ShiftBoardData = {
  departments: Department[];
  posts: Post[];
  slots: Slot[];
  users: AdminUser[];
  board: BoardData;
  /** ログイン中の管理者。自分の部門を最初に開く */
  meId?: number;
  /** 希望の提出状況（タブの「希望 25/39」）。ない場合は件数を出さない */
  status?: InputStatus[];
};

const CLOSED = { slot: null, person: null, from: null, panel: null };

/** シフト表（SPEC-22 §4-2）。見る・直す・公開を1つの画面で行う。選んだものはすべて URL に残す */
export function ShiftBoard() {
  const data = useLoaderData<ShiftBoardData>();
  const { departments, posts, users, meId } = data;
  const own = users.find((u) => u.id === meId)?.roles[0]?.departmentId;
  const deptId = useDeptId(departments, own);
  const isDesktop = useIsDesktop();
  const setQuery = useSetQueryParams();
  const [dayParam] = useQueryParam('day');
  const [viewParam] = useQueryParam('view');
  const [slotParam] = useQueryParam('slot');
  const [personParam] = useQueryParam('person');
  const [fromParam] = useQueryParam('from');
  const [panel] = useQueryParam('panel');
  const [shortOnly, setShortOnly] = useState(false);
  const [underOnly, setUnderOnly] = useState(false);
  const [query, setSearch] = useState('');

  const loaded = useMemo(() => ({ ...data.board, slots: data.slots }), [data]);
  const { state, run, undo, canUndo, sending, commit, reload } = useBoardState(
    loaded,
    posts,
    deptId,
  );
  const auto = useAutoRun(deptId, commit);
  const proposal = auto.run?.proposal;
  const source = useMemo(() => {
    // 調整の対象日でない枠は出さない
    const excluded = new Set(state.excludedSlotIds);
    return { ...state, slots: state.slots.filter((s) => !excluded.has(s.id)), posts, users };
  }, [state, posts, users]);
  const board = useMemo(() => createBoard(source), [source]);

  const deptSlots = useMemo(
    () =>
      source.slots
        .filter((s) => board.inDepartment(s, deptId))
        .sort((a, b) => a.startsAt.localeCompare(b.startsAt) || a.id - b.id),
    [source, board, deptId],
  );
  const missingIn = (slots: Slot[]) => slots.reduce((n, s) => n + board.missing(s), 0);
  const days = [...new Set(deptSlots.map((s) => dateKey(s.startsAt)))].sort();
  const day = days.includes(dayParam ?? '') ? dayParam! : (days[0] ?? '');
  const daySlots = deptSlots.filter((s) => dateKey(s.startsAt) === day);
  const shortSlots = deptSlots.filter((s) => board.missing(s) > 0);
  const deptPosts = posts.filter((p) => postDepartments(p).includes(deptId));
  const people = users
    .filter(
      (u) =>
        u.roles.some((r) => r.departmentId === deptId) ||
        board.slotsOf(u.id).some((s) => board.inDepartment(s, deptId)),
    )
    .sort((a, b) => a.name.localeCompare(b.name, 'ja'));
  const names = useMemo(() => shortNames(users), [users]);

  // 公開は部門の枠すべてが対象（調整の対象日でない枠も含む。サーバーと同じ）
  const changes = publicationChanges(state, state.slots).filter((c) => {
    const post = board.postById.get((c.after ?? c.before)!.postId);
    return post ? postDepartments(post).includes(deptId) : c.departmentId === deptId;
  });
  const publishedPeople = peopleCount(
    state.published.filter((p) => {
      const post = board.postById.get(p.postId);
      return post ? postDepartments(post).includes(deptId) : p.departmentId === deptId;
    }),
  );
  const changed = peopleCount(changes);
  const warned = deptSlots.reduce(
    (n, s) => n + board.inside(s.id).filter((id) => board.warnings(id, s).length > 0).length,
    0,
  );

  const view = viewParam === 'people' ? 'people' : 'posts';
  const slot = deptSlots.find((s) => s.id === Number(slotParam)) ?? null;
  const person = board.userById.get(Number(personParam)) ?? null;
  const from =
    person && fromParam && board.inside(Number(fromParam)).includes(person.id)
      ? Number(fromParam)
      : undefined;

  const close = () => setQuery(CLOSED);
  const openSlot = (id: number) =>
    slot?.id === id && isDesktop ? close() : setQuery({ ...CLOSED, slot: String(id) });
  const openPerson = (id: number, fromSlot?: number) =>
    setQuery({
      ...CLOSED,
      person: String(id),
      from: fromSlot === undefined ? null : String(fromSlot),
    });
  const openPanel = (name: 'auto' | 'publish') =>
    setQuery({ ...CLOSED, panel: panel === name ? null : name });
  const gotoSlot = (next: Slot | null) => {
    if (!next) return;
    setQuery({
      ...CLOSED,
      day: dateKey(next.startsAt),
      slot: String(next.id),
      view: null,
    });
    setTimeout(() => {
      document.getElementById(`slot-${next.id}`)?.scrollIntoView({ block: 'nearest' });
    }, 0);
  };
  const onOp = (op: BoardOp) => {
    run(op);
    // 移動の元の枠から出たので、移動先の強調を終える
    if (person && op.kind !== 'slot') setQuery({ from: null });
    // スマホでは、枠がうまったら次の不足へ進む（22-FR-19）
    if (!isDesktop && slot && op.kind !== 'slot' && op.kind !== 'remove') {
      const others = shortSlots.filter((s) => s.id !== slot.id);
      if (board.missing(slot) === 1 && others.length > 0) gotoSlot(nextShortage(others, day, slot));
    }
  };

  const table: TableProps = {
    board,
    slots: daySlots,
    names,
    published: state.published,
    // 案は、そのパネルを開いている間だけ表に重ねる
    proposal: panel === 'auto' ? proposal : null,
    selection: { slotId: slot?.id, userId: person?.id, from },
    onSlot: openSlot,
    onPerson: openPerson,
    onMove: (userId, a, b) => onOp({ kind: 'move', userId, from: a, to: b }),
  };

  let title: string = T.shortageTitle;
  let body: ReactNode = null;
  if (panel === 'publish') {
    title = TEXTS.common.publish;
    body = (
      <PublishPanel
        board={board}
        departmentId={deptId}
        changes={changes}
        publishedPeople={publishedPeople}
        unconfirmed={state.unconfirmed
          .filter((u) => u.departmentId === deptId)
          .map((u) => u.userId)}
        missing={missingIn(deptSlots)}
        warned={warned}
        busy={sending}
        onPublish={commit}
      />
    );
  } else if (panel === 'auto') {
    title = proposal ? T.autoProposalTitle : T.autoAssignButton;
    body = <AutoPanel key={deptId} board={board} auto={auto} busy={sending} />;
  } else if (slot) {
    title = `${mdRange(slot.startsAt, slot.endsAt)} ${board.postById.get(slot.postId)?.name ?? ''}`;
    body = (
      <SlotPanel
        board={board}
        slot={slot}
        onOp={onOp}
        onPerson={openPerson}
        warnedBy={(next) => newlyWarned(source, slot, next)}
      />
    );
  } else if (person) {
    title = person.name;
    body = (
      <PersonPanel
        board={board}
        user={person}
        day={day}
        from={from}
        slots={daySlots}
        onOp={onOp}
        onPerson={openPerson}
      />
    );
  }
  const open = body !== null;
  // 閉じるアニメーションの間も、直前の内容を出しておく
  const last = useRef({ title, body });
  if (open) last.current = { title, body };
  const status = slot && (
    <Badge variant={board.missing(slot) > 0 ? 'destructive' : 'secondary'}>
      {board.missing(slot) > 0 ? T.shortageBadge(board.missing(slot)) : T.sufficientBadge}
    </Badge>
  );

  const undoButton = (
    <Button variant="outline" disabled={!canUndo} onClick={undo}>
      <Undo2 aria-hidden />
      {TEXTS.shiftBoard.undo}
    </Button>
  );
  const autoButton = (
    <Button variant="outline" aria-pressed={panel === 'auto'} onClick={() => openPanel('auto')}>
      {T.autoAssignButton}
      {proposal && <Badge variant="success">{T.proposalBadge}</Badge>}
    </Button>
  );
  const publishButton = (
    <Button aria-pressed={panel === 'publish'} onClick={() => openPanel('publish')}>
      {changed > 0
        ? T.publishButton(changed)
        : publishedPeople > 0
          ? TEXTS.adminForm.published
          : TEXTS.common.publish}
    </Button>
  );
  // スマホの一覧は、不足の枠を先に出す
  const shown = [
    ...daySlots.filter((s) => board.missing(s) > 0),
    ...(shortOnly ? [] : daySlots.filter((s) => board.missing(s) === 0)),
  ];
  const underTarget = (u: AdminUser) =>
    u.targetMinutes !== null && board.minutesOf(u.id) < u.targetMinutes;

  return (
    <Page full>
      <PageHeader
        title={T.shiftBoardTitle}
        actions={
          <>
            <ShiftMoreMenu />
            {isDesktop && (
              <>
                {undoButton}
                {autoButton}
                {publishButton}
              </>
            )}
          </>
        }
      />
      <ShiftTabs current="board" requests={data.status ? requestCount(data.status) : undefined} />
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={String(deptId)}
          onValueChange={(v) => v !== null && setQuery({ ...CLOSED, dept: v, day: null })}
        >
          <SelectTrigger
            className="min-w-0 flex-1 sm:w-56 sm:flex-none"
            aria-label={T.departmentLabel}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {departments.map((d) => {
              const n = missingIn(source.slots.filter((s) => board.inDepartment(s, d.id)));
              return (
                <SelectItem key={d.id} value={String(d.id)}>
                  {n > 0 ? T.departmentShortageOption(d.name, n) : d.name}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
        <Tabs
          value={view}
          onValueChange={(v) => setQuery({ view: v === 'people' ? 'people' : null })}
        >
          <TabsList aria-label={TEXTS.common.show}>
            <TabsTrigger value="posts">{T.postTab}</TabsTrigger>
            <TabsTrigger value="people">{T.personTab}</TabsTrigger>
          </TabsList>
        </Tabs>
        <IconButton
          aria-label={TEXTS.common.update}
          variant="ghost"
          disabled={sending}
          onClick={() => void reload().catch(() => undefined)}
        >
          <RefreshCw aria-hidden />
        </IconButton>
      </div>

      {days.length === 0 ? (
        <EmptyState title={T.noSlotsTitle} />
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Tabs value={day} onValueChange={(v) => setQuery({ ...CLOSED, day: String(v) })}>
              <TabsList
                aria-label={T.dayTabsLabel}
                className="h-auto! flex-wrap justify-start gap-1"
              >
                {days.map((d) => {
                  const n = missingIn(deptSlots.filter((s) => dateKey(s.startsAt) === d));
                  return (
                    <TabsTrigger
                      key={d}
                      value={d}
                      className="min-h-11 flex-none gap-1.5 lg:min-h-8"
                    >
                      {md(d)}
                      {n > 0 && <Badge variant="destructive">{n}</Badge>}
                    </TabsTrigger>
                  );
                })}
              </TabsList>
            </Tabs>
            {shortSlots.length > 0 && (
              <span className="text-destructive text-sm font-semibold">
                {TEXTS.shiftBoard.shortage(missingIn(deptSlots), shortSlots.length)}
              </span>
            )}
            {isDesktop && shortSlots.length > 0 && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => gotoSlot(nextShortage(shortSlots, day, slot))}
              >
                {T.nextShortage}
                <ChevronRight aria-hidden />
              </Button>
            )}
          </div>

          <div className="items-start gap-4 lg:grid lg:grid-cols-[minmax(0,1fr)_21rem]">
            <div className="min-w-0 space-y-3">
              {view === 'people' ? (
                <>
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <Input
                      type="search"
                      aria-label={T.searchByNameInput}
                      placeholder={T.searchByNameInput}
                      className="sm:max-w-xs"
                      value={query}
                      onChange={(e) => setSearch(e.target.value)}
                    />
                    <Checkbox
                      id="under-target"
                      checked={underOnly}
                      onCheckedChange={(v) => setUnderOnly(v === true)}
                    />
                    <Label htmlFor="under-target" className="-ml-2 flex min-h-11 items-center">
                      {T.underGoalFilter}
                    </Label>
                  </div>
                  <PeopleTable
                    {...table}
                    departmentId={deptId}
                    people={people.filter(
                      (u) => u.name.includes(query.trim()) && (!underOnly || underTarget(u)),
                    )}
                  />
                </>
              ) : isDesktop ? (
                <PostTable {...table} posts={deptPosts} departmentId={deptId} />
              ) : (
                <>
                  <div className="flex min-h-11 items-center gap-2">
                    <Checkbox
                      id="short-only"
                      checked={shortOnly}
                      onCheckedChange={(v) => setShortOnly(v === true)}
                    />
                    <Label htmlFor="short-only" className="flex min-h-11 flex-1 items-center">
                      {T.shortageOnlyFilter}
                    </Label>
                  </div>
                  <SlotList {...table} slots={shown} />
                  {shown.length === 0 && (
                    <p className="text-muted-foreground text-sm">{T.noShortageLabel}</p>
                  )}
                </>
              )}
            </div>
            {isDesktop && (
              <aside
                aria-label={title}
                className="bg-card sticky top-4 max-h-[calc(100dvh-2rem)] new-design:top-15 new-design:max-h-[calc(100dvh-4.75rem)] overflow-y-auto rounded-lg border p-4"
              >
                <div className="mb-3 flex items-center gap-2">
                  <h2 className="min-w-0 flex-1 font-semibold break-words tabular-nums">{title}</h2>
                  {status}
                  {open && (
                    <IconButton
                      aria-label={T.closeAsideButton}
                      variant="ghost"
                      size="icon-sm"
                      onClick={close}
                    >
                      <XIcon aria-hidden />
                    </IconButton>
                  )}
                </div>
                {body ?? <ShortagePanel board={board} slots={daySlots} onSlot={gotoSlot} />}
              </aside>
            )}
          </div>
        </>
      )}

      {!isDesktop && (
        <>
          <ActionBar>
            <div className="flex gap-2 [&>*]:flex-1 [&>*]:px-2">
              {shortSlots.length > 0 && (
                <Button
                  variant="outline"
                  onClick={() => gotoSlot(nextShortage(shortSlots, day, slot))}
                >
                  {T.nextShortage}
                </Button>
              )}
              {autoButton}
              {publishButton}
            </div>
          </ActionBar>
          <Sheet open={open} onOpenChange={(o) => !o && close()}>
            <SheetContent
              side="bottom"
              className="gap-3 px-4 pt-4 pb-[calc(1rem+env(safe-area-inset-bottom))]"
            >
              <SheetHeader>
                <SheetTitle className="text-base tabular-nums">{last.current.title}</SheetTitle>
                <div className="flex flex-wrap items-center gap-2 empty:hidden">
                  {status}
                  {canUndo && (
                    <Button variant="ghost" size="sm" onClick={undo}>
                      <Undo2 aria-hidden />
                      {TEXTS.shiftBoard.undo}
                    </Button>
                  )}
                  {slot && shortSlots.some((s) => s.id !== slot.id) && (
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => gotoSlot(nextShortage(shortSlots, day, slot))}
                    >
                      {T.nextShortage}
                      <ChevronRight aria-hidden />
                    </Button>
                  )}
                </div>
              </SheetHeader>
              {last.current.body}
            </SheetContent>
          </Sheet>
        </>
      )}
    </Page>
  );
}
