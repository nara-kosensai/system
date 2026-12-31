import { Minus, Plus } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import {
  Badge,
  Button,
  Checkbox,
  IconButton,
  Input,
  Label,
  Radio,
  RadioGroup,
  Spinner,
  toast,
} from '@kosensai/ui';
import { confirmApi, type AdminUser, type Proposal, type RunMode, type Slot } from '../../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Notice } from '@/components/Page';
import type { BoardOp } from '@/lib/boardOps';
import { dateKey, hm, hoursLabel, mdRange, minutesBetween } from '@/lib/datetime';
import type { ShiftAt, ShiftChange } from '@/lib/publication';
import { REASON, type Board, type Candidate, type Reason } from '@/lib/shiftBoard';
import type { AutoRun } from './useAutoRun';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftboardPanels;

const range = (s: { startsAt: string; endsAt: string }) => `${hm(s.startsAt)}–${hm(s.endsAt)}`;
export const slotLabel = (board: Board, s: Slot) =>
  `${range(s)} ${board.postById.get(s.postId)?.name ?? ''}`;

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-1" aria-label={title}>
      <h3 className="text-muted-foreground text-sm font-medium">{title}</h3>
      {children}
    </section>
  );
}

/** 名前と時間の行。右に操作を置く */
function PersonRow({
  user,
  minutes,
  wants,
  note,
  warnings = [],
  children,
}: Candidate & { note?: string; warnings?: Reason[]; children: ReactNode }) {
  return (
    <li className="flex min-h-12 items-center gap-2 py-1">
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-x-2">
          <span className="font-medium break-words">{user.name}</span>
          {wants && (
            <span className="text-text-success text-xs font-semibold">{T.wantsToJoinLabel}</span>
          )}
          {warnings.map((r) => (
            <span key={r} className="text-destructive text-xs font-semibold">
              ⚠ {REASON[r]}
            </span>
          ))}
        </p>
        <p className="text-muted-foreground text-xs tabular-nums">
          {note ?? hoursLabel(minutes)}
          {!note &&
            user.targetMinutes !== null &&
            T.goalHoursSuffix(hoursLabel(user.targetMinutes))}
        </p>
      </div>
      <div className="flex shrink-0 gap-1.5">{children}</div>
    </li>
  );
}

function Stepper({
  label,
  value,
  min,
  onChange,
}: {
  label: string;
  value: number;
  min: number;
  onChange: (v: number) => void;
}) {
  return (
    <div className="flex items-center gap-2" role="group" aria-label={label}>
      <span className="flex-1 text-sm font-medium">{label}</span>
      <IconButton
        aria-label={T.decreaseLabel(label)}
        variant="outline"
        disabled={value <= min}
        onClick={() => onChange(value - 1)}
      >
        <Minus aria-hidden />
      </IconButton>
      <span aria-live="polite" className="min-w-8 text-center font-semibold tabular-nums">
        {value}
      </span>
      <IconButton
        aria-label={T.increaseLabel(label)}
        variant="outline"
        onClick={() => onChange(value + 1)}
      >
        <Plus aria-hidden />
      </IconButton>
    </div>
  );
}

/** 枠の時間。警告が増える人がいれば、保存の前に示す */
function SlotTime({
  slot,
  warnedBy,
  nameOf,
  onSave,
}: {
  slot: Slot;
  warnedBy: (next: Partial<Slot>) => { userId: number; reasons: Reason[] }[];
  nameOf: (id: number) => string;
  onSave: (next: Partial<Slot>) => void;
}) {
  const [start, setStart] = useState(hm(slot.startsAt));
  const [end, setEnd] = useState(hm(slot.endsAt));
  useEffect(() => {
    setStart(hm(slot.startsAt));
    setEnd(hm(slot.endsAt));
  }, [slot.id, slot.startsAt, slot.endsAt]);
  const day = dateKey(slot.startsAt);
  const at = (t: string) => new Date(`${day}T${t}`);
  const valid = /^\d\d:\d\d$/.test(start) && /^\d\d:\d\d$/.test(end) && at(start) < at(end);
  const next = valid ? { startsAt: at(start).toISOString(), endsAt: at(end).toISOString() } : null;
  const changed = start !== hm(slot.startsAt) || end !== hm(slot.endsAt);
  const warned = next && changed ? warnedBy(next) : [];
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (next) onSave(next);
      }}
    >
      <div className="flex items-end gap-2">
        <div className="min-w-0 flex-1">
          <Label htmlFor="slot-start">{TEXTS.common.start}</Label>
          <Input
            id="slot-start"
            type="time"
            step={300}
            value={start}
            onChange={(e) => setStart(e.target.value)}
          />
        </div>
        <div className="min-w-0 flex-1">
          <Label htmlFor="slot-end">{T.endTimeLabel}</Label>
          <Input
            id="slot-end"
            type="time"
            step={300}
            value={end}
            onChange={(e) => setEnd(e.target.value)}
          />
        </div>
        <Button type="submit" variant="outline" disabled={!next || !changed}>
          {TEXTS.common.change}
        </Button>
      </div>
      {warned.length > 0 && (
        <Notice kind="warning">
          {warned
            .map((w) => `${nameOf(w.userId)}（${w.reasons.map((r) => REASON[r]).join('、')}）`)
            .join('、')}
        </Notice>
      )}
    </form>
  );
}

export function SlotPanel({
  board,
  slot,
  onOp,
  onPerson,
  warnedBy,
}: {
  board: Board;
  slot: Slot;
  onOp: (op: BoardOp) => void;
  onPerson: (userId: number, from?: number) => void;
  warnedBy: (next: Partial<Slot>) => { userId: number; reasons: Reason[] }[];
}) {
  const [query, setQuery] = useState('');
  const [showBlocked, setShowBlocked] = useState(false);
  useEffect(() => {
    setQuery('');
    setShowBlocked(false);
  }, [slot.id]);
  const { free, busy, blocked } = board.candidates(slot);
  const members = board.inside(slot.id).flatMap((id) => board.userById.get(id) ?? []);
  const full = members.length >= slot.maxPeople;
  const match = (c: Candidate) => c.user.name.includes(query.trim());
  const add = (userId: number) => onOp({ kind: 'add', userId, slotId: slot.id });
  const edit = (next: Partial<Slot>) =>
    onOp({ kind: 'slot', before: slot, after: { ...slot, ...next } });
  // 部門外の人は多いので、名前で探したときだけ出す
  const others = blocked.filter(
    (c) => match(c) && (c.reason !== 'not_in_department' || query.trim() !== ''),
  );
  return (
    <div className="space-y-4">
      <Group title={T.memberCountTitle(members.length)}>
        <ul className="divide-y">
          {members.map((user) => (
            <PersonRow
              key={user.id}
              user={user}
              wants={board.wants(user.id, slot)}
              minutes={board.minutesOf(user.id)}
              warnings={board.warnings(user.id, slot)}
            >
              <Button
                variant="outline"
                aria-label={T.moveMemberAria(user.name)}
                onClick={() => onPerson(user.id, slot.id)}
              >
                {T.moveButton}
              </Button>
              <Button
                variant="outline"
                aria-label={TEXTS.shiftBoard.removePerson(user.name)}
                onClick={() => onOp({ kind: 'remove', userId: user.id, slotId: slot.id })}
              >
                {TEXTS.common.remove}
              </Button>
            </PersonRow>
          ))}
        </ul>
      </Group>

      {free.length + busy.length + blocked.length > 8 && (
        <Input
          type="search"
          aria-label={T.searchByName}
          placeholder={T.searchByName}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      )}
      <Group title={T.candidatesTitle}>
        <ul className="divide-y">
          {free.filter(match).map((c) => (
            <PersonRow key={c.user.id} {...c}>
              <Button
                disabled={full}
                aria-label={TEXTS.shiftBoard.addPerson(c.user.name)}
                onClick={() => add(c.user.id)}
              >
                {TEXTS.common.add}
              </Button>
            </PersonRow>
          ))}
        </ul>
        {free.filter(match).length === 0 && (
          <p className="text-muted-foreground text-sm">{T.noCandidates}</p>
        )}
        {full && <p className="text-muted-foreground text-sm">{T.capacityLabel(slot.maxPeople)}</p>}
      </Group>

      {busy.some(match) && (
        <Group title={T.otherSlotTitle}>
          <ul className="divide-y">
            {busy.filter(match).map((c) => (
              <PersonRow key={c.user.id} {...c} note={slotLabel(board, c.at)}>
                <Button
                  variant="outline"
                  disabled={full}
                  aria-label={T.moveToThisSlotAria(c.user.name)}
                  onClick={() =>
                    onOp({ kind: 'move', userId: c.user.id, from: c.at.id, to: slot.id })
                  }
                >
                  {T.moveButton}
                </Button>
              </PersonRow>
            ))}
          </ul>
        </Group>
      )}

      {(others.length > 0 || showBlocked) && (
        <div>
          <Button
            variant="ghost"
            className="-ml-3"
            aria-expanded={showBlocked || query.trim() !== ''}
            onClick={() => setShowBlocked(!showBlocked)}
          >
            {T.outOfCandidatesCount(others.length)}
          </Button>
          {(showBlocked || query.trim() !== '') && (
            <ul className="divide-y">
              {others.map((c) => (
                <PersonRow key={c.user.id} {...c} note={REASON[c.reason]}>
                  {c.reason !== 'double_booked' && (
                    <Button
                      variant="outline"
                      disabled={full}
                      aria-label={`${TEXTS.shiftBoard.addPerson(c.user.name)}（${REASON[c.reason]}）`}
                      onClick={() => add(c.user.id)}
                    >
                      {TEXTS.common.add}
                    </Button>
                  )}
                </PersonRow>
              ))}
            </ul>
          )}
        </div>
      )}

      <Group title={T.slotTitle}>
        <div className="space-y-2">
          <Stepper
            label={T.requiredHeadcount}
            value={slot.minPeople}
            min={0}
            onChange={(v) => edit({ minPeople: v, maxPeople: Math.max(v, slot.maxPeople) })}
          />
          <Stepper
            label={T.maxHeadcount}
            value={slot.maxPeople}
            min={Math.max(1, slot.minPeople)}
            onChange={(v) => edit({ maxPeople: v })}
          />
          <SlotTime
            slot={slot}
            warnedBy={warnedBy}
            nameOf={(id) => board.userById.get(id)?.name ?? ''}
            onSave={edit}
          />
        </div>
      </Group>
    </div>
  );
}

const TYPE = { want: T.typeWant, ng: T.typeNg } as const;

export function PersonPanel({
  board,
  user,
  day,
  from,
  slots,
  onOp,
  onPerson,
}: {
  board: Board;
  user: AdminUser;
  day: string;
  /** 移動の元の枠 */
  from: number | undefined;
  /** 移動先にできる、今の部門の枠 */
  slots: Slot[];
  onOp: (op: BoardOp) => void;
  onPerson: (userId: number, from?: number) => void;
}) {
  const mine = board.slotsOf(user.id).filter((s) => dateKey(s.startsAt) === day);
  const minutes = board.minutesOf(user.id);
  const wishes = board
    .wishesOf(user.id)
    .filter((a) => dateKey(a.start) === day)
    .sort((a, b) => a.start - b.start);
  const targets = from === undefined ? [] : slots.filter((s) => board.canMove(user, from, s));
  const target = user.targetMinutes;
  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        {target !== null && target > 0 && (
          <div className="bg-muted h-2 overflow-hidden rounded-full" aria-hidden>
            <div
              className="bg-primary h-full"
              style={{ width: `${Math.min(100, (minutes / target) * 100)}%` }}
            />
          </div>
        )}
        <p className="text-sm tabular-nums">
          {T.totalPrefix} {hoursLabel(minutes)}
          {target !== null && T.goalHoursSuffix(hoursLabel(target))}
          {user.maxMinutes !== null && T.limitHoursSuffix(hoursLabel(user.maxMinutes))}
        </p>
      </div>
      <Group title={T.shiftTitle}>
        <ul className="divide-y">
          {mine.map((s) => (
            <li key={s.id} className="flex min-h-12 items-center gap-2 py-1">
              <span className="min-w-0 flex-1 text-sm font-medium tabular-nums">
                {slotLabel(board, s)}
                {board.warnings(user.id, s).map((r) => (
                  <span key={r} className="text-destructive block text-xs">
                    ⚠ {REASON[r]}
                  </span>
                ))}
              </span>
              <Button
                variant={from === s.id ? 'default' : 'outline'}
                aria-pressed={from === s.id}
                aria-label={T.moveFromSlotAria(slotLabel(board, s))}
                onClick={() => onPerson(user.id, from === s.id ? undefined : s.id)}
              >
                {T.moveButton}
              </Button>
              <Button
                variant="outline"
                aria-label={T.removeFromSlotAria(slotLabel(board, s))}
                onClick={() => onOp({ kind: 'remove', userId: user.id, slotId: s.id })}
              >
                {TEXTS.common.remove}
              </Button>
            </li>
          ))}
        </ul>
        {mine.length === 0 && <p className="text-muted-foreground text-sm">{TEXTS.common.none}</p>}
      </Group>
      {from !== undefined && (
        <Group title={T.moveTargetTitle}>
          <ul className="space-y-1.5">
            {targets.map((s) => (
              <li key={s.id}>
                <Button
                  variant="outline"
                  className="h-auto min-h-11 w-full justify-between rounded-lg px-3 py-2 text-left whitespace-normal sm:h-auto"
                  onClick={() => onOp({ kind: 'move', userId: user.id, from, to: s.id })}
                >
                  <span className="tabular-nums">{slotLabel(board, s)}</span>
                  <span className="flex shrink-0 gap-1">
                    {board.wants(user.id, s) && <Badge variant="success">◎</Badge>}
                    {board.missing(s) > 0 && (
                      <Badge variant="destructive">{T.targetShortageBadge(board.missing(s))}</Badge>
                    )}
                  </span>
                </Button>
              </li>
            ))}
          </ul>
          {targets.length === 0 && (
            <p className="text-muted-foreground text-sm">{TEXTS.common.none}</p>
          )}
        </Group>
      )}
      {wishes.length > 0 && (
        <Group title={T.requestsTitle}>
          <ul className="text-sm tabular-nums">
            {wishes.map((a, i) => (
              <li key={i}>
                {hm(a.start)}–{hm(a.end)} {TYPE[a.type]}
              </li>
            ))}
          </ul>
        </Group>
      )}
    </div>
  );
}

const shiftLine = (board: Board, s: ShiftAt) =>
  `${mdRange(s.startsAt, s.endsAt)} ${board.postById.get(s.postId)?.name ?? ''}`;

export function PublishPanel({
  board,
  departmentId,
  changes,
  publishedPeople,
  unconfirmed,
  missing,
  warned,
  busy,
  onPublish,
}: {
  board: Board;
  departmentId: number;
  changes: ShiftChange[];
  publishedPeople: number;
  /** 前の公開の変更を、まだ確認していない人 */
  unconfirmed: number[];
  missing: number;
  warned: number;
  busy: boolean;
  onPublish: (
    fn: (version: string) => Promise<{ changed: number }>,
  ) => Promise<{ changed: number } | null>;
}) {
  const confirm = useConfirm();
  const people = [...new Set(changes.map((c) => c.userId))];
  async function publish() {
    const done = await onPublish((version) => confirmApi.confirm(departmentId, version));
    if (done) toast.success(T.publishedNotifiedToast(done.changed));
  }
  async function unpublish() {
    const ok = await confirm({
      title: T.unpublishConfirmTitle,
      description: T.unpublishConfirmBody(publishedPeople),
      confirmLabel: TEXTS.common.release,
      destructive: true,
    });
    if (!ok) return;
    const done = await onPublish(() => confirmApi.unconfirm(departmentId));
    if (done) toast.success(T.unpublishedToast);
  }
  return (
    <div className="space-y-4">
      {(missing > 0 || warned > 0) && (
        <Notice kind="warning">
          {[
            missing > 0 && T.publishShortageNotice(missing),
            warned > 0 && T.publishWarningNotice(warned),
          ]
            .filter(Boolean)
            .join(T.bulletSeparator)}
        </Notice>
      )}
      {people.length === 0 && <p className="text-muted-foreground text-sm">{T.noChanges}</p>}
      <ul className="space-y-3">
        {people.map((id) => (
          <li key={id}>
            <p className="font-medium">{board.userById.get(id)?.name ?? '?'}</p>
            {changes
              .filter((c) => c.userId === id)
              .map((c) => (
                <p key={c.slotId} className="text-muted-foreground text-sm tabular-nums">
                  {c.before && c.after
                    ? T.changeLine(shiftLine(board, c.before), shiftLine(board, c.after))
                    : c.after
                      ? TEXTS.shiftBoard.addedLine(shiftLine(board, c.after))
                      : c.before && TEXTS.shiftBoard.cancelledLine(shiftLine(board, c.before))}
                </p>
              ))}
          </li>
        ))}
      </ul>
      {people.length > 0 && (
        <div className="bg-background sticky bottom-0 py-2">
          <Button className="w-full" disabled={busy} onClick={() => void publish()}>
            {TEXTS.shiftBoard.publishTo(people.length)}
          </Button>
        </div>
      )}
      {unconfirmed.length > 0 && (
        <Group title={TEXTS.shiftBoard.unconfirmedCount(unconfirmed.length)}>
          <p className="text-sm">
            {unconfirmed.map((id) => board.userById.get(id)?.name ?? '?').join('、')}
          </p>
        </Group>
      )}
      {publishedPeople > 0 && (
        <Button
          variant="ghost"
          className="text-destructive -ml-3"
          disabled={busy}
          onClick={() => void unpublish()}
        >
          {T.unpublishButton}
        </Button>
      )}
    </div>
  );
}

const PHASE: Record<string, string> = {
  queued: T.phaseQueued,
  loading: T.phaseLoading,
  solving: T.phaseSolving,
  saving: T.phaseSaving,
};
const MODES: { value: RunMode; label: string }[] = [
  { value: 'fill', label: T.modesFill },
  { value: 'rebuild', label: TEXTS.shiftBoard.recreateAll },
];

/** 自動割り当て。結果は案として出し、「適用」するまで割り当てを変えない（22-FR-30〜33） */
export function AutoPanel({ board, auto, busy }: { board: Board; auto: AutoRun; busy: boolean }) {
  const { run, now, pending, error } = auto;
  const [mode, setMode] = useState<RunMode>('fill');
  const [balanceHours, setBalance] = useState(false);
  if (run?.status === 'running')
    return (
      <p className="flex items-center gap-2 text-sm tabular-nums" role="status">
        <Spinner />
        {PHASE[run.phase] ?? run.phase}{' '}
        {Math.max(0, Math.round(minutesBetween(run.startedAt, now) * 60))}
        {T.secondsUnit}
      </p>
    );
  if (run?.proposal)
    return (
      <ProposalView
        board={board}
        proposal={run.proposal}
        missing={run.result?.shortagePeople ?? 0}
        busy={busy || pending}
        onApply={() => void auto.apply()}
        onDiscard={() => void auto.discard()}
      />
    );
  return (
    <div className="space-y-4">
      <RadioGroup
        aria-label={T.targetLabel}
        className="gap-0"
        value={mode}
        onValueChange={(v) => setMode(v as RunMode)}
      >
        {MODES.map((m) => (
          <Label key={m.value} className="flex min-h-11 items-center gap-2 font-normal">
            <Radio value={m.value} />
            {m.label}
          </Label>
        ))}
      </RadioGroup>
      {mode === 'rebuild' && (
        <p className="text-muted-foreground text-sm">{T.autoAssignKeepNote}</p>
      )}
      <Label className="flex min-h-11 items-center gap-2 border-t pt-2 font-normal">
        <Checkbox checked={balanceHours} onCheckedChange={(v) => setBalance(v === true)} />
        {T.equalizeHoursOption}
      </Label>
      <Button
        className="w-full"
        disabled={pending || busy}
        onClick={() => void auto.start({ mode, balanceHours })}
      >
        {TEXTS.shiftBoard.createDraft}
      </Button>
      {run?.status === 'failed' && <ErrorAlert>{run.error}</ErrorAlert>}
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </div>
  );
}

function ProposalView({
  board,
  proposal,
  missing,
  busy,
  onApply,
  onDiscard,
}: {
  board: Board;
  proposal: Proposal;
  /** 適用したあとの不足 */
  missing: number;
  busy: boolean;
  onApply: () => void;
  onDiscard: () => void;
}) {
  const { add, remove } = proposal;
  const people = [...new Set([...add, ...remove].map((p) => p.userId))];
  const lines = (
    line: (shift: string) => string,
    pairs: { userId: number; slotId: number }[],
    userId: number,
  ) =>
    pairs
      .filter((p) => p.userId === userId)
      .flatMap((p) => board.slotById.get(p.slotId) ?? [])
      .sort((a, b) => a.startsAt.localeCompare(b.startsAt))
      .map((s) => (
        <p key={s.id} className="text-muted-foreground text-sm tabular-nums">
          {line(`${mdRange(s.startsAt, s.endsAt)} ${board.postById.get(s.postId)?.name ?? ''}`)}
        </p>
      ));
  return (
    <div className="space-y-4">
      <p className="text-sm font-medium">
        {people.length === 0 ? T.noChanges : T.proposalSummary(add.length, remove.length, missing)}
      </p>
      <ul className="space-y-3">
        {people.map((id) => (
          <li key={id}>
            <p className="font-medium">{board.userById.get(id)?.name ?? '?'}</p>
            {lines(TEXTS.shiftBoard.addedLine, add, id)}
            {lines(TEXTS.shiftBoard.cancelledLine, remove, id)}
          </li>
        ))}
      </ul>
      <div className="bg-card sticky bottom-0 flex gap-2 py-2 [&>*]:flex-1">
        <Button variant="outline" disabled={busy} onClick={onDiscard}>
          {people.length === 0 ? T.closeButton : T.discardButton}
        </Button>
        {people.length > 0 && (
          <Button disabled={busy} onClick={onApply}>
            {TEXTS.shiftBoard.apply}
          </Button>
        )}
      </div>
    </div>
  );
}

/** 何も選んでいないとき（PC）。今の部門と日の不足を出す */
export function ShortagePanel({
  board,
  slots,
  onSlot,
}: {
  board: Board;
  slots: Slot[];
  onSlot: (slot: Slot) => void;
}) {
  const short = slots.filter((s) => board.missing(s) > 0);
  if (short.length === 0) return <p className="text-muted-foreground text-sm">{T.noShortage}</p>;
  return (
    <ul className="space-y-1.5">
      {short.map((s) => (
        <li key={s.id}>
          <Button
            variant="outline"
            className="h-auto min-h-11 w-full justify-between rounded-lg px-3 py-2 text-left whitespace-normal sm:h-auto"
            onClick={() => onSlot(s)}
          >
            <span className="tabular-nums">{slotLabel(board, s)}</span>
            <Badge variant="destructive">{T.targetShortageBadge(board.missing(s))}</Badge>
          </Button>
        </li>
      ))}
    </ul>
  );
}
