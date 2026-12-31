import type {
  AdminUser,
  AssignmentRow,
  BoardAvailability,
  Post,
  Slot,
  ViolationReason,
} from '../api';
import { dateKey } from './datetime';
import { TEXTS } from './texts';

const T = TEXTS.shiftBoard;

/** 枠に入れない理由。at は時間の重なる枠 */
export type Reason = ViolationReason;
export const REASON: Record<Reason, string> = {
  unavailable: T.reasonUnavailable,
  double_booked: T.reasonDoubleBooked,
  not_in_department: T.reasonNotInDepartment,
  post_restricted: T.reasonPostRestricted,
  over_capacity: T.reasonOverCapacity,
};

export type Pair = { userId: number; slotId: number };
export type Candidate = { user: AdminUser; wants: boolean; minutes: number };
export type Busy = Candidate & { at: Slot };
export type Blocked = Candidate & { reason: Reason };

type Source = {
  slots: Slot[];
  posts: Post[];
  users: AdminUser[];
  assignments: Pick<AssignmentRow, 'userId' | 'slotId'>[];
  availabilities: BoardAvailability[];
};

const span = (s: Slot) => ({ start: Date.parse(s.startsAt), end: Date.parse(s.endsAt) });
type Span = { start: number; end: number };
const overlaps = (a: Span, b: Span) => a.start < b.end && b.start < a.end;

/** 持ち場に入れる部門（合同の部門を含む） */
export const postDepartments = (p: Post) => [p.departmentId, ...p.sharedDepartmentIds];

/**
 * シフト表の計算（候補・移動先・不足・警告）。サーバーの model.ts と同じ規則を画面で求め、操作をすぐに反映する。
 * 保存のときは、サーバーがもう一度確かめる。
 */
export function createBoard({ slots, posts, users, assignments, availabilities }: Source) {
  const slotById = new Map(slots.map((s) => [s.id, s]));
  const postById = new Map(posts.map((p) => [p.id, p]));
  const userById = new Map(users.map((u) => [u.id, u]));
  const bySlot = new Map<number, number[]>();
  const byUser = new Map<number, number[]>();
  const push = (m: Map<number, number[]>, k: number, v: number) => {
    const list = m.get(k);
    if (list) list.push(v);
    else m.set(k, [v]);
  };
  for (const a of assignments) {
    if (!slotById.has(a.slotId)) continue;
    push(bySlot, a.slotId, a.userId);
    push(byUser, a.userId, a.slotId);
  }
  const wishes = new Map<number, BoardAvailability[]>();
  for (const a of availabilities) wishes.set(a.userId, [...(wishes.get(a.userId) ?? []), a]);

  const departmentsOf = (slot: Slot) => {
    const post = postById.get(slot.postId);
    return post ? postDepartments(post) : [slot.departmentId];
  };
  const inside = (slotId: number) => bySlot.get(slotId) ?? [];
  const slotsOf = (userId: number) =>
    (byUser.get(userId) ?? [])
      .map((id) => slotById.get(id)!)
      .sort((a, b) => a.startsAt.localeCompare(b.startsAt));
  const minutesOf = (userId: number) =>
    slotsOf(userId).reduce((n, s) => n + (span(s).end - span(s).start) / 60_000, 0);
  const missing = (slot: Slot) => Math.max(0, slot.minPeople - inside(slot.id).length);

  /** 時間の重なりと定員を除いた、入れない理由 */
  const ineligible = (user: AdminUser, slot: Slot): Reason | null => {
    const departments = departmentsOf(slot);
    if (!user.roles.some((r) => departments.includes(r.departmentId))) return 'not_in_department';
    const post = postById.get(slot.postId);
    if (post?.restricted && !post.memberIds.includes(user.id)) return 'post_restricted';
    const t = span(slot);
    return (wishes.get(user.id) ?? []).some((a) => a.type === 'ng' && overlaps(a, t))
      ? 'unavailable'
      : null;
  };
  /** この枠と時間の重なる、その人の別の枠。except は「移動」の元の枠 */
  const clash = (userId: number, slot: Slot, except?: number) =>
    slotsOf(userId).find(
      (s) => s.id !== slot.id && s.id !== except && overlaps(span(s), span(slot)),
    ) ?? null;
  const wants = (userId: number, slot: Slot) => {
    const departments = departmentsOf(slot);
    const t = span(slot);
    return (wishes.get(userId) ?? []).some(
      (a) =>
        a.type === 'want' &&
        a.departmentId !== null &&
        departments.includes(a.departmentId) &&
        overlaps(a, t),
    );
  };
  const remain = (c: Candidate) =>
    c.user.targetMinutes === null ? -Infinity : c.user.targetMinutes - c.minutes;
  /** おすすめ順: 入りたい人、目標までの残りが多い人、勤務時間が少ない人 */
  const byRecommendation = (a: Candidate, b: Candidate) =>
    Number(b.wants) - Number(a.wants) ||
    (remain(a) === remain(b) ? 0 : remain(b) - remain(a)) ||
    a.minutes - b.minutes ||
    a.user.id - b.user.id;

  const candidates = (slot: Slot) => {
    const free: Candidate[] = [];
    const busy: Busy[] = [];
    const blocked: Blocked[] = [];
    for (const user of users) {
      if (inside(slot.id).includes(user.id)) continue;
      const c = { user, wants: wants(user.id, slot), minutes: minutesOf(user.id) };
      const reason = ineligible(user, slot);
      const at = clash(user.id, slot);
      if (reason) blocked.push({ ...c, reason });
      else if (!at) free.push(c);
      // 重なる枠が1つだけなら、その枠から移せる
      else if (!clash(user.id, slot, at.id)) busy.push({ ...c, at });
      else blocked.push({ ...c, reason: 'double_booked' });
    }
    return {
      free: free.sort(byRecommendation),
      busy: busy.sort(byRecommendation),
      blocked: blocked.sort((a, b) => a.reason.localeCompare(b.reason) || a.user.id - b.user.id),
    };
  };
  const canMove = (user: AdminUser, from: number, to: Slot) =>
    to.id !== from &&
    !inside(to.id).includes(user.id) &&
    inside(to.id).length < to.maxPeople &&
    !ineligible(user, to) &&
    !clash(user.id, to, from);
  const warnings = (userId: number, slot: Slot): Reason[] => {
    const user = userById.get(userId);
    const out: Reason[] = [];
    const reason = user && ineligible(user, slot);
    if (reason) out.push(reason);
    if (clash(userId, slot)) out.push('double_booked');
    if (inside(slot.id).length > slot.maxPeople) out.push('over_capacity');
    return out;
  };

  return {
    slots,
    users,
    slotById,
    postById,
    userById,
    departmentsOf,
    inside,
    slotsOf,
    minutesOf,
    missing,
    ineligible,
    wants,
    candidates,
    canMove,
    warnings,
    wishesOf: (userId: number) => wishes.get(userId) ?? [],
    inDepartment: (slot: Slot, departmentId: number) => departmentsOf(slot).includes(departmentId),
  };
}
export type Board = ReturnType<typeof createBoard>;

/** 枠の時間・人数を変えたら、新しく警告が出る人（保存の前に示す） */
export function newlyWarned(
  source: Source,
  slot: Slot,
  next: Partial<Slot>,
): { userId: number; reasons: Reason[] }[] {
  const before = createBoard(source);
  const changed = { ...slot, ...next };
  const after = createBoard({
    ...source,
    slots: source.slots.map((s) => (s.id === slot.id ? changed : s)),
  });
  return after.inside(slot.id).flatMap((userId) => {
    const old = before.warnings(userId, slot);
    const reasons = after.warnings(userId, changed).filter((r) => !old.includes(r));
    return reasons.length > 0 ? [{ userId, reasons }] : [];
  });
}

/** 表の中の短い名前。姓だけにし、同じ姓の人がいれば名の1文字を足す。姓名の区切りがなければそのまま */
export function shortNames(users: Pick<AdminUser, 'id' | 'name'>[]): Map<number, string> {
  const parts = users.map((u) => {
    const [family = u.name, given = ''] = u.name.trim().split(/\s+/);
    return { id: u.id, family, given };
  });
  const count = new Map<string, number>();
  for (const p of parts) count.set(p.family, (count.get(p.family) ?? 0) + 1);
  return new Map(
    parts.map((p) => [
      p.id,
      count.get(p.family)! > 1 ? `${p.family} ${p.given[0] ?? ''}`.trim() : p.family,
    ]),
  );
}

const HOUR = 3_600_000;

/** 1日の時間軸。枠の範囲を1時間単位に広げ、位置と幅を割合で返す */
export function timeAxis(slots: Pick<Slot, 'startsAt' | 'endsAt'>[]) {
  if (slots.length === 0) return null;
  const floor = (t: number) => {
    const d = new Date(t);
    d.setMinutes(0, 0, 0);
    return d.getTime();
  };
  const from = floor(Math.min(...slots.map((s) => Date.parse(s.startsAt))));
  const to = floor(Math.max(...slots.map((s) => Date.parse(s.endsAt))) + HOUR - 1);
  const pct = (t: number) => ((Math.min(Math.max(t, from), to) - from) / (to - from)) * 100;
  return {
    hours: Array.from({ length: Math.round((to - from) / HOUR) }, (_, i) => from + i * HOUR),
    pos: (start: number, end: number) => ({
      left: `${pct(start)}%`,
      width: `${pct(end) - pct(start)}%`,
    }),
    /** 軸の外にはみ出すだけの範囲は出さない */
    visible: (start: number, end: number) => start < to && end > from,
  };
}

/** 次の不足。今の日の時刻順で、続きがなければ次の日へ。最後まで行ったら先頭に戻る */
export function nextShortage(slots: Slot[], day: string, current: Slot | null): Slot | null {
  const sorted = [...slots].sort((a, b) => a.startsAt.localeCompare(b.startsAt) || a.id - b.id);
  const after = sorted.find((s) =>
    current
      ? s.startsAt > current.startsAt || (s.startsAt === current.startsAt && s.id > current.id)
      : dateKey(s.startsAt) >= day,
  );
  return after ?? sorted[0] ?? null;
}
