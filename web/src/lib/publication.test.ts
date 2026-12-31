import { describe, expect, it } from 'vitest';
import type { AssignmentRow, PublishedShift, Slot } from '../api';
import { peopleCount, publicationChanges } from './publication';

const slot = (id: number, h: number): Slot => ({
  id,
  departmentId: 1,
  postId: 1,
  startsAt: `2026-11-07T0${h}:00:00.000Z`,
  endsAt: `2026-11-07T0${h + 1}:00:00.000Z`,
  minPeople: 1,
  maxPeople: 2,
});
const row = (userId: number, slotId: number): AssignmentRow => ({
  userId,
  slotId,
  source: 'manual',
  locked: true,
  status: 'draft',
});
const pub = (userId: number, s: Slot): PublishedShift => ({
  userId,
  slotId: s.id,
  departmentId: 1,
  postId: s.postId,
  post: '受付',
  startsAt: s.startsAt,
  endsAt: s.endsAt,
});

describe('publicationChanges', () => {
  const [a, b] = [slot(1, 1), slot(2, 3)];

  it('同じなら差はない', () => {
    expect(publicationChanges({ assignments: [row(1, 1)], published: [pub(1, a)] }, [a])).toEqual(
      [],
    );
  });

  it('追加・取り消し・枠の時間の変更を出す', () => {
    const changes = publicationChanges(
      { assignments: [row(1, 2), row(2, 1)], published: [pub(1, a), pub(2, slot(1, 5))] },
      [a, b],
    );
    expect(changes).toMatchObject([
      { userId: 1, slotId: 2, before: null, after: { startsAt: b.startsAt } },
      { userId: 2, slotId: 1, before: { startsAt: slot(1, 5).startsAt }, after: {} },
      { userId: 1, slotId: 1, before: { startsAt: a.startsAt }, after: null },
    ]);
    expect(peopleCount(changes)).toBe(2);
  });

  it('消した枠の予定も、取り消しとして出す', () => {
    expect(publicationChanges({ assignments: [], published: [pub(1, a)] }, [])).toMatchObject([
      { userId: 1, slotId: 1, after: null },
    ]);
  });
});
