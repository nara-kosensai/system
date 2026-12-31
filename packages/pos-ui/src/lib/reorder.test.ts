import { describe, expect, it } from 'vitest';
import { indexAt, moveItem } from './reorder';

describe('並び替え', () => {
  it('項目を移し、範囲の外は端に寄せる', () => {
    expect(moveItem(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a']);
    expect(moveItem(['a', 'b', 'c'], 2, -1)).toEqual(['c', 'a', 'b']);
    expect(moveItem(['a', 'b', 'c'], 5, 0)).toEqual(['a', 'b', 'c']);
  });

  it('高さから行の位置を決める', () => {
    const rows = [
      { top: 0, bottom: 10 },
      { top: 10, bottom: 20 },
    ];
    expect(indexAt(-5, rows)).toBe(0);
    expect(indexAt(15, rows)).toBe(1);
    expect(indexAt(99, rows)).toBe(1);
  });
});
