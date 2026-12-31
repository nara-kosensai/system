import { describe, expect, it } from 'vitest';
import { cellState, hourCells } from './slotCells';

const h = (n: number) => n * 3_600_000;

describe('hourCells', () => {
  it('枠に重なる時間を、1時間ごとの行にする。枠のない時間は出さない', () => {
    const spans = [
      { start: h(9), end: h(11) },
      { start: h(9), end: h(10) }, // 別の持ち場の同じ時間の枠
      { start: h(13.5), end: h(14.5) },
    ];
    expect(hourCells(spans).map((c) => [c.start / h(1), c.end / h(1)])).toEqual([
      [9, 10],
      [10, 11],
      [13, 14],
      [14, 15],
    ]);
  });
  it('枠がなければ空', () => expect(hourCells([])).toEqual([]));
});

describe('cellState', () => {
  const cell = { start: h(9), end: h(10) };
  const want = (start: number, end: number) => ({
    type: 'want' as const,
    departmentId: 1,
    start,
    end,
  });

  it('マス全体が塗られていれば on', () => {
    expect(cellState([want(h(8), h(11))], 1, 'want', cell)).toBe('on');
  });
  it('隣り合う2つの入力でマス全体が埋まっていても on', () => {
    expect(cellState([want(h(9), h(9.5)), want(h(9.5), h(10))], 1, 'want', cell)).toBe('on');
  });
  it('一部だけなら partial', () => {
    expect(cellState([want(h(9), h(9.5))], 1, 'want', cell)).toBe('partial');
  });
  it('別の部門や別の種類は数えない', () => {
    expect(cellState([want(h(9), h(10))], 2, 'want', cell)).toBe('off');
    expect(cellState([{ ...want(h(9), h(10)), type: 'ok' }], 1, 'want', cell)).toBe('off');
  });
});
