import { describe, expect, it } from 'vitest';
import { candidatesOf, validExtension } from './dueExtensions';

describe('締切の延長', () => {
  it('構成員ごとの回答は団体で一つにし、まだ出していない団体を先に並べる', () => {
    const row = (participationId: string, status: 'approved' | 'draft') => ({
      participationId,
      organizationName: '団体',
      participationName: participationId,
      status,
    });
    const list = candidatesOf([
      row('済み', 'approved'),
      row('途中', 'approved'),
      row('途中', 'draft'),
    ]);
    expect(list.map((c) => [c.participationId, c.open])).toEqual([
      ['途中', true],
      ['済み', false],
    ]);
  });

  it('新しい締切は、元の締切と今より後', () => {
    const due = '2026-12-20T15:00:00Z';
    const now = Date.parse('2026-12-21T00:00:00Z');
    expect(validExtension('2026-12-20T16:00:00Z', due, now)).toBe(false);
    expect(validExtension('2026-12-22T00:00:00Z', due, now)).toBe(true);
    expect(validExtension('2026-12-20T15:00:00Z', due, 0)).toBe(false);
    expect(validExtension(undefined, due, now)).toBe(false);
  });
});
