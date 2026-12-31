import type { AssignmentRow, Slot } from '../api';

/** シフト表の操作。どれも逆の操作があり、「元に戻す」に使う */
export type BoardOp =
  | { kind: 'add' | 'remove'; userId: number; slotId: number }
  | { kind: 'move'; userId: number; from: number; to: number }
  | { kind: 'slot'; before: Slot; after: Slot };

export type BoardRows = { assignments: AssignmentRow[]; slots: Slot[] };

export function inverse(op: BoardOp): BoardOp {
  switch (op.kind) {
    case 'add':
      return { ...op, kind: 'remove' };
    case 'remove':
      return { ...op, kind: 'add' };
    case 'move':
      return { ...op, from: op.to, to: op.from };
    case 'slot':
      return { ...op, before: op.after, after: op.before };
  }
}

const without = (rows: AssignmentRow[], userId: number, slotId: number) =>
  rows.filter((a) => a.userId !== userId || a.slotId !== slotId);
const row = (userId: number, slotId: number): AssignmentRow => ({
  userId,
  slotId,
  source: 'manual',
  locked: true,
  status: 'draft',
});

/** サーバーの応答を待たずに、画面の内容へ反映する */
export function applyOp<T extends BoardRows>(state: T, op: BoardOp): T {
  switch (op.kind) {
    case 'add':
      return {
        ...state,
        assignments: [
          ...without(state.assignments, op.userId, op.slotId),
          row(op.userId, op.slotId),
        ],
      };
    case 'remove':
      return { ...state, assignments: without(state.assignments, op.userId, op.slotId) };
    case 'move':
      return {
        ...state,
        assignments: [
          ...without(without(state.assignments, op.userId, op.from), op.userId, op.to),
          row(op.userId, op.to),
        ],
      };
    case 'slot':
      return { ...state, slots: state.slots.map((s) => (s.id === op.after.id ? op.after : s)) };
  }
}
