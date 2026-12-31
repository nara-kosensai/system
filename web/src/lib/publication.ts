import type { AssignData, PublishedShift, Slot } from '../api';

export type ShiftAt = { postId: number; startsAt: string; endsAt: string };
/** 公開版と編集中の割り当ての差。before が null なら追加、after が null なら取り消し */
export type ShiftChange = {
  userId: number;
  slotId: number;
  departmentId: number;
  before: ShiftAt | null;
  after: ShiftAt | null;
};

const at = ({ postId, startsAt, endsAt }: ShiftAt): ShiftAt => ({ postId, startsAt, endsAt });
const same = (a: ShiftAt, b: ShiftAt) =>
  a.postId === b.postId &&
  Date.parse(a.startsAt) === Date.parse(b.startsAt) &&
  Date.parse(a.endsAt) === Date.parse(b.endsAt);

/** 未公開の変更（サーバーの diffPublication と同じ規則。公開すると、ここに出る人だけに通知する） */
export function publicationChanges(
  { assignments, published }: Pick<AssignData, 'assignments' | 'published'>,
  slots: Slot[],
): ShiftChange[] {
  const slotById = new Map(slots.map((s) => [s.id, s]));
  const key = (s: { userId: number; slotId: number }) => `${s.userId}:${s.slotId}`;
  const old = new Map(published.map((p) => [key(p), p]));
  const out: ShiftChange[] = [];
  for (const { userId, slotId } of assignments) {
    const slot = slotById.get(slotId);
    if (!slot) continue;
    const before = old.get(key({ userId, slotId }));
    old.delete(key({ userId, slotId }));
    if (before && same(before, slot)) continue;
    out.push({
      userId,
      slotId,
      departmentId: slot.departmentId,
      before: before ? at(before) : null,
      after: at(slot),
    });
  }
  for (const p of old.values())
    out.push({
      userId: p.userId,
      slotId: p.slotId,
      departmentId: p.departmentId,
      before: at(p),
      after: null,
    });
  return out;
}

export const peopleCount = (changes: { userId: number }[]) =>
  new Set(changes.map((c) => c.userId)).size;

/** 公開した時点の枠。人のいない枠は今の枠のまま、公開後に消した枠も含める */
export function publishedSlots(slots: Slot[], published: PublishedShift[]): Slot[] {
  const out = new Map(slots.map((s) => [s.id, s]));
  for (const { slotId, departmentId, postId, startsAt, endsAt } of published)
    out.set(slotId, {
      minPeople: 0,
      maxPeople: 0,
      ...out.get(slotId),
      id: slotId,
      departmentId,
      postId,
      startsAt,
      endsAt,
    });
  return [...out.values()];
}
