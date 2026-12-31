import { describe, expect, it } from 'vitest';
import { diffRows, summaryRows } from './auditDiff';

describe('diffRows', () => {
  it('lists only the changed fields with Japanese labels', () => {
    const rows = diffRows({ name: '太郎', isAdmin: false }, { name: '太郎', isAdmin: true });
    expect(rows).toEqual([{ key: 'isAdmin', label: '管理者', before: 'いいえ', after: 'はい' }]);
  });
  it('shows every field for creations and deletions', () => {
    expect(diffRows(null, { name: '花子' })).toEqual([
      { key: 'name', label: '名前', before: null, after: '花子' },
    ]);
    expect(diffRows({ name: '花子' }, null)).toEqual([
      { key: 'name', label: '名前', before: '花子', after: null },
    ]);
  });
  it('returns nothing when nothing changed', () => {
    expect(diffRows({ a: 1 }, { a: 1 })).toEqual([]);
  });
});

describe('summaryRows', () => {
  it('shows before → after for changes that have both sides', () => {
    expect(summaryRows({ before: { name: '太郎' }, after: { name: '次郎' } })).toEqual([
      { key: 'name', label: '名前', value: '太郎 → 次郎' },
    ]);
  });
  it('lists the fields as they are when there is no before / after', () => {
    expect(summaryRows({ count: 3, locked: true })).toEqual([
      { key: 'count', label: '件数', value: '3' },
      { key: 'locked', label: 'ピン留め', value: 'はい' },
    ]);
  });
  it('returns nothing for empty changes', () => {
    expect(summaryRows(undefined)).toEqual([]);
  });
});
