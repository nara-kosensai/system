import { TEXTS } from '@/lib/texts';
import { AlertTriangle } from 'lucide-react';
import { useRef, useState } from 'react';
import { cn } from '@kosensai/ui';
import type { AdminUser, Post, Proposal, PublishedShift, Slot } from '../../api';
import { hm, hoursLabel } from '@/lib/datetime';
import { REASON, timeAxis, type Board } from '@/lib/shiftBoard';

const T = TEXTS.shiftboardTables;

/** 表で選んでいるもの。from があれば、その枠からの移動先を選んでいる */
export type Selection = { slotId?: number; userId?: number; from?: number };

export type TableProps = {
  board: Board;
  /** 今の部門と日の枠 */
  slots: Slot[];
  names: Map<number, string>;
  published: PublishedShift[];
  /** 表に重ねる自動割り当ての案 */
  proposal?: Proposal | null;
  selection: Selection;
  onSlot: (slotId: number) => void;
  onPerson: (userId: number, from?: number) => void;
  onMove: (userId: number, from: number, to: number) => void;
};

const ms = (s: Slot) => [Date.parse(s.startsAt), Date.parse(s.endsAt)] as const;
const inSlot = (pairs: Proposal['add'] | undefined, slotId: number) =>
  (pairs ?? []).filter((p) => p.slotId === slotId).map((p) => p.userId);
const isNew = (published: PublishedShift[], userId: number, slotId: number) =>
  !published.some((p) => p.userId === userId && p.slotId === slotId);

export function NeedLabel({ board, slot }: { board: Board; slot: Slot }) {
  const missing = board.missing(slot);
  return missing > 0 ? (
    <span className="text-destructive font-semibold">{T.needShortage(missing)}</span>
  ) : (
    <span className="text-muted-foreground">{T.needCountPeople(board.inside(slot.id).length)}</span>
  );
}

/** 名前の札。◎ は「入りたい」、⚠ は警告、緑の枠は未公開 */
function PersonChip({
  board,
  slot,
  user,
  name,
  fresh,
  leaving,
  selected,
  ...drag
}: {
  board: Board;
  slot: Slot;
  user: AdminUser;
  name: string;
  fresh: boolean;
  /** 案を適用すると外れる */
  leaving: boolean;
  selected: boolean;
  onClick?: () => void;
  onDragStart?: () => void;
  onDragEnd?: () => void;
}) {
  const warnings = board.warnings(user.id, slot).map((r) => REASON[r]);
  const wants = board.wants(user.id, slot);
  const status = [
    wants && T.wantsToJoinStatus,
    fresh && T.unpublishedStatus,
    leaving && TEXTS.shiftBoard.cancelInDraft,
    ...warnings,
  ]
    .filter(Boolean)
    .join('、');
  return (
    <button
      type="button"
      draggable
      title={status ? `${user.name}（${status}）` : user.name}
      aria-label={status ? `${user.name}（${status}）` : user.name}
      aria-pressed={selected}
      className={cn(
        'bg-card focus-visible:ring-ring max-w-full cursor-pointer truncate rounded-md border px-1.5 py-0.5 text-[13px] leading-5 focus-visible:ring-2 focus-visible:outline-none',
        fresh && 'border-success',
        leaving && 'border-dashed line-through opacity-60',
        warnings.length > 0 && 'border-destructive text-destructive',
        selected && 'bg-primary text-primary-foreground border-primary',
      )}
      {...drag}
    >
      {warnings.length > 0 && <AlertTriangle className="mr-0.5 inline size-3" aria-hidden />}
      {wants && '◎ '}
      {name}
    </button>
  );
}

const HEAD = 'flex w-24 shrink-0 flex-col justify-center px-3';

function Hours({ axis, side }: { axis: NonNullable<ReturnType<typeof timeAxis>>; side?: string }) {
  return (
    <div className="text-muted-foreground bg-muted/50 flex border-b text-xs" aria-hidden>
      <div className={HEAD} />
      <div className="flex min-w-0 flex-1">
        {axis.hours.map((h) => (
          <div key={h} className="min-w-0 flex-1 border-l py-1.5 pl-1 tabular-nums">
            {hm(h)}
          </div>
        ))}
      </div>
      {side && <div className="w-24 shrink-0 border-l px-2 py-1.5">{side}</div>}
    </div>
  );
}

/** 持ち場 × 時間。行の高さは入っている人数で決まり、時間軸は幅に合わせる */
export function PostTable({
  board,
  slots,
  posts,
  departmentId,
  names,
  published,
  proposal,
  selection,
  onSlot,
  onPerson,
  onMove,
}: TableProps & { posts: Post[]; departmentId: number }) {
  const drag = useRef<{ userId: number; from: number } | null>(null);
  const [dragging, setDragging] = useState<{ userId: number; from: number } | null>(null);
  const axis = timeAxis(slots);
  if (!axis) return null;
  const moving =
    dragging ??
    (selection.userId !== undefined && selection.from !== undefined
      ? { userId: selection.userId, from: selection.from }
      : null);
  const mover = moving ? board.userById.get(moving.userId) : undefined;
  const from = axis.hours[0]!;
  const minutes = axis.hours.length * 60;
  const col = (t: number) => Math.round((t - from) / 60_000 / 5) + 1;

  return (
    <div className="overflow-x-auto rounded-lg border">
      <div className="min-w-160">
        <Hours axis={axis} />
        {posts
          .filter((p) => slots.some((s) => s.postId === p.id))
          .map((post) => (
            <div key={post.id} className="flex border-b last:border-b-0">
              <div className={HEAD}>
                <span className="text-sm font-semibold break-words">{post.name}</span>
                {post.sharedDepartmentIds.length > 0 && (
                  <span className="text-muted-foreground text-xs">
                    {T.jointLabel}
                    {post.departmentId !== departmentId && T.otherDepartmentNote}
                  </span>
                )}
              </div>
              <ul
                aria-label={post.name}
                className="grid min-w-0 flex-1 gap-y-1 py-1.5"
                style={{ gridTemplateColumns: `repeat(${minutes / 5}, minmax(0, 1fr))` }}
              >
                {slots
                  .filter((s) => s.postId === post.id)
                  .map((s) => {
                    const [start, end] = ms(s);
                    const target = moving && mover && board.canMove(mover, moving.from, s);
                    return (
                      <li
                        key={s.id}
                        id={`slot-${s.id}`}
                        className={cn(
                          'relative mx-0.5 min-h-20 rounded-lg p-1',
                          board.missing(s) > 0 ? 'bg-assertive-soft' : 'bg-muted',
                          selection.slotId === s.id && 'ring-ring ring-2',
                          moving && !target && s.id !== moving.from && 'opacity-40',
                        )}
                        style={{ gridColumn: `${col(start)} / ${col(end)}` }}
                        onDragOver={(e) => target && e.preventDefault()}
                        onDrop={() => {
                          if (target && drag.current)
                            onMove(drag.current.userId, drag.current.from, s.id);
                          drag.current = null;
                          setDragging(null);
                        }}
                      >
                        <button
                          type="button"
                          aria-label={`${post.name} ${hm(start)}–${hm(end)}`}
                          aria-pressed={selection.slotId === s.id}
                          onClick={() => onSlot(s.id)}
                          className="focus-visible:ring-ring flex w-full cursor-pointer flex-wrap justify-between gap-x-1.5 rounded px-1 pb-1 text-left text-xs tabular-nums focus-visible:ring-2 focus-visible:outline-none"
                        >
                          <span className="text-muted-foreground">
                            {hm(start)}–{hm(end)}
                          </span>
                          <NeedLabel board={board} slot={s} />
                        </button>
                        <div className="flex flex-wrap gap-1">
                          {board.inside(s.id).map((id) => {
                            const user = board.userById.get(id);
                            return (
                              user && (
                                <PersonChip
                                  key={id}
                                  board={board}
                                  slot={s}
                                  user={user}
                                  name={names.get(id) ?? user.name}
                                  fresh={isNew(published, id, s.id)}
                                  leaving={inSlot(proposal?.remove, s.id).includes(id)}
                                  selected={selection.userId === id}
                                  onClick={() => onPerson(id, s.id)}
                                  onDragStart={() => {
                                    drag.current = { userId: id, from: s.id };
                                    // 描き直しでドラッグが切れないよう、始まってから移動先を強調する
                                    setTimeout(() => setDragging(drag.current), 0);
                                  }}
                                  onDragEnd={() => {
                                    drag.current = null;
                                    setDragging(null);
                                  }}
                                />
                              )
                            );
                          })}
                          {inSlot(proposal?.add, s.id).map((id) => (
                            <span
                              key={`add${id}`}
                              title={T.addedByProposal(board.userById.get(id)?.name)}
                              className="border-ring text-text-link max-w-full truncate rounded-md border border-dashed px-1.5 py-0.5 text-[13px] leading-5"
                            >
                              ＋{names.get(id)}
                            </span>
                          ))}
                        </div>
                        {target && (
                          <button
                            type="button"
                            aria-label={T.moveToSlotAria(post.name, hm(start), hm(end))}
                            onClick={() => onMove(moving.userId, moving.from, s.id)}
                            className="border-ring text-text-link bg-background/90 absolute inset-0 cursor-pointer rounded-lg border-2 text-sm font-semibold"
                          >
                            {board.wants(moving.userId, s) && '◎ '}
                            {T.moveAction}
                            {board.missing(s) > 0 && (
                              <span className="text-destructive block text-xs">
                                {T.needShortage(board.missing(s))}
                              </span>
                            )}
                          </button>
                        )}
                      </li>
                    );
                  })}
              </ul>
            </div>
          ))}
      </div>
    </div>
  );
}

/** 人 × 時間。斜線は入れない時間、薄い緑は入りたい時間、黒は割り当て。スマホでは名前の下に帯を出す */
export function PeopleTable({
  board,
  slots,
  people,
  departmentId,
  selection,
  onPerson,
}: TableProps & { people: AdminUser[]; departmentId: number }) {
  const axis = timeAxis(slots);
  if (!axis) return null;
  return (
    <div className="rounded-lg border">
      <div className="hidden lg:block">
        <Hours axis={axis} side={T.timeGoalHeader} />
      </div>
      <ul>
        {people.map((u) => {
          const minutes = board.minutesOf(u.id);
          const over = u.maxMinutes !== null && minutes > u.maxMinutes;
          return (
            <li key={u.id} className="border-b last:border-b-0">
              <button
                type="button"
                aria-pressed={selection.userId === u.id}
                onClick={() => onPerson(u.id)}
                className={cn(
                  'hover:bg-accent focus-visible:ring-ring grid w-full cursor-pointer grid-cols-[1fr_auto] items-center gap-y-1 px-3 py-2 text-left focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset lg:flex lg:h-11 lg:p-0',
                  selection.userId === u.id && 'bg-accent',
                )}
              >
                <span className="truncate text-sm font-medium lg:w-24 lg:shrink-0 lg:px-3">
                  {u.name}
                </span>
                <span
                  className={cn(
                    'text-muted-foreground text-xs tabular-nums lg:order-last lg:w-24 lg:shrink-0 lg:border-l lg:px-2',
                    over && 'text-destructive font-semibold',
                  )}
                >
                  {hoursLabel(minutes)}
                  {u.targetMinutes !== null && ` / ${hoursLabel(u.targetMinutes)}`}
                </span>
                <span
                  aria-hidden
                  className="bg-muted relative col-span-2 h-6 overflow-hidden rounded lg:h-full lg:min-w-0 lg:flex-1 lg:rounded-none lg:bg-transparent"
                >
                  {board
                    .wishesOf(u.id)
                    .filter((a) => axis.visible(a.start, a.end))
                    .filter(
                      (a) =>
                        a.type === 'ng' ||
                        slots.some((s) =>
                          board.departmentsOf(s).includes(a.departmentId ?? departmentId),
                        ),
                    )
                    .map((a, i) => (
                      <span
                        key={i}
                        className={cn(
                          'absolute inset-y-0',
                          a.type === 'ng'
                            ? 'bg-[repeating-linear-gradient(135deg,var(--border)_0_3px,transparent_3px_7px)]'
                            : 'bg-success/20',
                        )}
                        style={axis.pos(a.start, a.end)}
                      />
                    ))}
                  {board
                    .slotsOf(u.id)
                    .filter((s) => axis.visible(...ms(s)))
                    .map((s) => (
                      <span
                        key={s.id}
                        className={cn(
                          'border-background absolute inset-y-0.5 truncate rounded border px-1 text-center text-xs leading-5 lg:inset-y-1.5 lg:leading-7',
                          board.inDepartment(s, departmentId)
                            ? 'bg-primary text-primary-foreground'
                            : 'bg-muted-foreground text-background',
                        )}
                        style={axis.pos(...ms(s))}
                      >
                        {board.postById.get(s.postId)?.name}
                      </span>
                    ))}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/** スマホの一覧。時刻順の枠 */
export function SlotList({ board, slots, names, proposal, selection, onSlot }: TableProps) {
  return (
    <ul className="space-y-2">
      {slots.map((s) => (
        <li key={s.id} id={`slot-${s.id}`} className="scroll-my-24">
          <button
            type="button"
            aria-pressed={selection.slotId === s.id}
            onClick={() => onSlot(s.id)}
            className={cn(
              'focus-visible:ring-ring flex min-h-15 w-full cursor-pointer items-center gap-3 rounded-xl border px-3.5 py-2 text-left focus-visible:ring-2 focus-visible:outline-none',
              board.missing(s) > 0 && 'border-destructive/40 bg-assertive-soft',
              selection.slotId === s.id && 'ring-ring ring-2',
            )}
          >
            <span className="min-w-0 flex-1">
              <span className="flex flex-wrap items-baseline gap-x-2">
                <span className="font-semibold tabular-nums">
                  {hm(s.startsAt)}–{hm(s.endsAt)}
                </span>
                <span>{board.postById.get(s.postId)?.name}</span>
              </span>
              <span className="text-muted-foreground block text-sm break-words">
                {board
                  .inside(s.id)
                  .map((id) => {
                    const mark = board.warnings(id, s).length > 0 ? '⚠ ' : '';
                    return mark + (names.get(id) ?? '?');
                  })
                  .join('、') || T.zeroPeople}
                {inSlot(proposal?.add, s.id).map((id) => (
                  <span key={id} className="text-text-link">
                    {' '}
                    ＋{names.get(id)}
                  </span>
                ))}
              </span>
            </span>
            <span className="shrink-0 text-sm">
              <NeedLabel board={board} slot={s} />
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}
