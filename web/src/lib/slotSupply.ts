import type { Slot } from '../api';
import type { Board } from './shiftBoard';

/** 枠に入れる人数の見込み */
export type Supply = {
  slot: Slot;
  /** 入れる人数。希望をまだ出していない人も「入れる」と数える（割り当てと同じ扱い） */
  able: number;
  /** そのうち、まだ出していない人数 */
  waiting: number;
  /** 必要な人数の2倍以下で、足りなくなりやすい（22-FR-53） */
  tight: boolean;
  /** 必要な人数に届かない */
  short: boolean;
};

/** 枠ごとに「入れる人数」と「必要な人数」を比べる。余裕のない順に返す */
export function slotSupply(board: Board, slots: Slot[], waiting: Set<number>): Supply[] {
  return slots
    .filter((s) => s.minPeople > 0)
    .map((slot) => {
      const able = board.users.filter((u) => board.ineligible(u, slot) === null);
      return {
        slot,
        able: able.length,
        waiting: able.filter((u) => waiting.has(u.id)).length,
        tight: able.length <= slot.minPeople * 2,
        short: able.length < slot.minPeople,
      };
    })
    .sort(
      (a, b) =>
        a.able / a.slot.minPeople - b.able / b.slot.minPeople ||
        a.slot.startsAt.localeCompare(b.slot.startsAt) ||
        a.slot.id - b.slot.id,
    );
}
