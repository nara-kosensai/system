import { describe, expect, it } from 'vitest';
import type { AdminUser, BoardAvailability, Post, Slot } from '../api';
import { applyOp, inverse, type BoardOp } from './boardOps';
import { createBoard, newlyWarned, nextShortage, shortNames, timeAxis } from './shiftBoard';

const T = (h: number, d = 7) => new Date(2026, 10, d, h).toISOString();
const slot = (id: number, from: number, to: number, over: Partial<Slot> = {}): Slot => ({
  id,
  departmentId: 1,
  postId: 1,
  startsAt: T(from),
  endsAt: T(to),
  minPeople: 1,
  maxPeople: 2,
  ...over,
});
const post = (id: number, over: Partial<Post> = {}): Post => ({
  id,
  departmentId: 1,
  name: `持ち場${id}`,
  restricted: false,
  memberIds: [],
  sharedDepartmentIds: [],
  ...over,
});
const user = (id: number, over: Partial<AdminUser> = {}): AdminUser => ({
  id,
  email: `u${id}@example.test`,
  name: `人${id}`,
  isAdmin: false,
  targetMinutes: null,
  maxMinutes: null,
  groups: [],
  roles: [
    { departmentId: 1, requiresAvailability: true, kind: 'general', position: null, unitId: null },
  ],
  ...over,
});
const wish = (
  userId: number,
  type: 'want' | 'ng',
  from: number,
  to: number,
): BoardAvailability => ({
  userId,
  type,
  departmentId: type === 'want' ? 1 : null,
  start: Date.parse(T(from)),
  end: Date.parse(T(to)),
});
const outsider = (id: number) => user(id, { roles: [{ ...user(id).roles[0]!, departmentId: 9 }] });

describe('createBoard', () => {
  const slots = [
    slot(1, 9, 11),
    slot(2, 10, 12, { postId: 2 }),
    slot(3, 13, 14),
    slot(4, 9, 11, { postId: 3 }),
  ];
  const source = {
    slots,
    posts: [post(1), post(2), post(3, { restricted: true, memberIds: [2] })],
    users: [user(1), user(2, { targetMinutes: 300 }), user(3), user(4), outsider(5)],
    assignments: [{ userId: 3, slotId: 2 }],
    availabilities: [wish(1, 'want', 9, 10), wish(4, 'ng', 9, 12)],
  };
  const board = createBoard(source);

  it('候補を、入れる人・別の枠の人・候補外に分ける', () => {
    const c = board.candidates(slots[0]!);
    // 入りたい人、目標までの残りが多い人の順
    expect(c.free.map((x) => x.user.id)).toEqual([1, 2]);
    expect(c.busy.map((x) => [x.user.id, x.at.id])).toEqual([[3, 2]]);
    expect(c.blocked.map((x) => [x.user.id, x.reason])).toEqual([
      [5, 'not_in_department'],
      [4, 'unavailable'],
    ]);
  });
  it('持ち場の担当でない人は候補外', () => {
    const c = board.candidates(slots[3]!);
    expect(c.free.map((x) => x.user.id)).toEqual([2]);
    expect(c.blocked.find((x) => x.user.id === 1)?.reason).toBe('post_restricted');
  });
  it('移動は、元の枠との重なりを数えず、定員の枠には移せない', () => {
    expect(board.canMove(source.users[2]!, 2, slots[0]!)).toBe(true);
    const full = createBoard({ ...source, slots: [{ ...slots[0]!, maxPeople: 0 }, slots[1]!] });
    expect(full.canMove(source.users[2]!, 2, full.slotById.get(1)!)).toBe(false);
  });
  it('枠の時間を変えて重なる人を、保存の前に出す', () => {
    const s = { ...source, assignments: [...source.assignments, { userId: 3, slotId: 3 }] };
    expect(newlyWarned(s, slots[2]!, { startsAt: T(11) })).toEqual([
      { userId: 3, reasons: ['double_booked'] },
    ]);
    expect(newlyWarned(s, slots[2]!, { endsAt: T(15) })).toEqual([]);
  });
});

describe('表の補助', () => {
  it('同じ姓の人だけ、名の1文字を足す', () => {
    const names = shortNames([
      { id: 1, name: '山田 太郎' },
      { id: 2, name: '山田　花子' },
      { id: 3, name: '佐藤 次郎' },
      { id: 4, name: '鈴木一郎' },
    ]);
    expect([...names.values()]).toEqual(['山田 太', '山田 花', '佐藤', '鈴木一郎']);
  });
  it('次の不足は、今の日から次の日へ進み、先頭に戻る', () => {
    const list = [
      slot(1, 9, 10),
      slot(2, 11, 12),
      slot(3, 9, 10, { startsAt: T(9, 8), endsAt: T(10, 8) }),
    ];
    expect(nextShortage(list, '2026-11-07', null)?.id).toBe(1);
    expect(nextShortage(list, '2026-11-08', null)?.id).toBe(3);
    expect(nextShortage(list, '2026-11-07', list[1]!)?.id).toBe(3);
    expect(nextShortage(list, '2026-11-08', list[2]!)?.id).toBe(1);
    expect(nextShortage([], '2026-11-07', null)).toBeNull();
  });
  it('時間軸は1時間単位に広げる', () => {
    const axis = timeAxis([
      { startsAt: new Date(2026, 10, 7, 9, 30).toISOString(), endsAt: T(11) },
    ])!;
    expect(axis.hours).toHaveLength(2);
    expect(axis.pos(Date.parse(T(10)), Date.parse(T(11)))).toEqual({ left: '50%', width: '50%' });
  });
});

describe('boardOps', () => {
  const state = {
    slots: [slot(1, 9, 10), slot(2, 11, 12)],
    assignments: [
      { userId: 1, slotId: 1, source: 'manual', locked: true, status: 'draft' } as const,
    ],
  };
  const ops: BoardOp[] = [
    { kind: 'add', userId: 2, slotId: 1 },
    { kind: 'remove', userId: 1, slotId: 1 },
    { kind: 'move', userId: 1, from: 1, to: 2 },
    { kind: 'slot', before: state.slots[0]!, after: { ...state.slots[0]!, minPeople: 3 } },
  ];
  it.each(ops)('$kind は逆の操作で元に戻る', (op) => {
    const next = applyOp(state, op);
    expect(next).not.toEqual(state);
    expect(applyOp(next, inverse(op))).toEqual(state);
  });
});
