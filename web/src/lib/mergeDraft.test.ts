import { describe, expect, it } from 'vitest';
import { mergeDraft, sameValue, unitOf } from './mergeDraft';

describe('mergeDraft（三方向のマージ）', () => {
  const cases: Array<{
    name: string;
    base: Record<string, unknown>;
    mine: Record<string, unknown>;
    server: Record<string, unknown>;
    merged: Record<string, unknown>;
    conflicts: string[];
  }> = [
    {
      name: '変更がなければ、そのまま',
      base: { a: 1 },
      mine: { a: 1 },
      server: { a: 1 },
      merged: { a: 1 },
      conflicts: [],
    },
    {
      name: '相手だけが変えた項目は相手の値を取り込む',
      base: { a: 1, b: 'x' },
      mine: { a: 1, b: 'x' },
      server: { a: 2, b: 'x' },
      merged: { a: 2, b: 'x' },
      conflicts: [],
    },
    {
      name: '自分だけが変えた項目は自分の値を残す',
      base: { a: 1, b: 'x' },
      mine: { a: 5, b: 'x' },
      server: { a: 1, b: 'x' },
      merged: { a: 5, b: 'x' },
      conflicts: [],
    },
    {
      name: '両方が同じ値に変えたなら衝突しない',
      base: { a: 1 },
      mine: { a: 3 },
      server: { a: 3 },
      merged: { a: 3 },
      conflicts: [],
    },
    {
      name: '両方が違う値に変えた項目だけ衝突',
      base: { a: 1, b: 1 },
      mine: { a: 2, b: 9 },
      server: { a: 3, b: 1 },
      merged: { b: 9 },
      conflicts: ['a'],
    },
    {
      name: '相手が消した項目を、自分が変えていなければ消す',
      base: { a: 1, b: 2 },
      mine: { a: 1, b: 2 },
      server: { a: 1 },
      merged: { a: 1 },
      conflicts: [],
    },
    {
      name: '相手が消し、自分が変えた項目は衝突',
      base: { a: 1 },
      mine: { a: 2 },
      server: {},
      merged: {},
      conflicts: ['a'],
    },
    {
      name: '相手が足した項目は取り込む',
      base: {},
      mine: {},
      server: { c: 'new' },
      merged: { c: 'new' },
      conflicts: [],
    },
    {
      name: '自分が足し、相手が別に足したら衝突',
      base: {},
      mine: { c: 'mine' },
      server: { c: 'theirs' },
      merged: {},
      conflicts: ['c'],
    },
    {
      name: 'その他（__other）は元の項目と一つの単位として扱う（相手が自由記述だけ変えた）',
      base: { q: 'その他', q__other: 'a' },
      mine: { q: 'その他', q__other: 'a' },
      server: { q: 'その他', q__other: 'b' },
      merged: { q: 'その他', q__other: 'b' },
      conflicts: [],
    },
    {
      name: '元の項目と自由記述が別々に変わったら、同じ単位として衝突',
      base: { q: '他', q__other: 'a' },
      mine: { q: 'その他', q__other: 'a' },
      server: { q: '他', q__other: 'b' },
      merged: {},
      conflicts: ['q'],
    },
    {
      name: '配列・オブジェクトは中身で比べる（鍵の順は問わない）',
      base: { t: [{ x: 1, y: 2 }] },
      mine: { t: [{ x: 1, y: 2 }] },
      server: { t: [{ y: 2, x: 1 }, { x: 3 }] },
      merged: { t: [{ y: 2, x: 1 }, { x: 3 }] },
      conflicts: [],
    },
  ];

  it.each(cases)('$name', ({ base, mine, server, merged, conflicts }) => {
    const out = mergeDraft(base, mine, server);
    expect(out.merged).toEqual(merged);
    expect(out.conflicts).toEqual(conflicts);
  });

  it('unitOf は __other を元の鍵にする', () => {
    expect(unitOf('a__other')).toBe('a');
    expect(unitOf('a')).toBe('a');
  });

  it('sameValue は undefined の鍵を無いものとして比べる', () => {
    expect(sameValue({ a: 1, b: undefined }, { a: 1 })).toBe(true);
    expect(sameValue([1], [1, 2])).toBe(false);
  });
});

describe('表の行ごとの取り込み', () => {
  const r = (id: string, over: Record<string, unknown> = {}) => ({ id, a: '1', b: '1', ...over });
  const merge = (b: unknown[], m: unknown[], s: unknown[]) =>
    mergeDraft({ t: b }, { t: m }, { t: s });

  it('別々に足した行は両方残す', () => {
    expect(merge([r('x')], [r('x'), r('m')], [r('x'), r('s')])).toEqual({
      merged: { t: [r('x'), r('s'), r('m')] },
      conflicts: [],
    });
  });
  it('同じ行の別々の列は両方残す', () => {
    expect(merge([r('x')], [r('x', { a: '2' })], [r('x', { b: '3' })]).merged).toEqual({
      t: [r('x', { a: '2', b: '3' })],
    });
  });
  it('片方が消し、もう片方が触っていない行は消える', () => {
    expect(merge([r('x'), r('y')], [r('y', { a: '2' })], [r('x'), r('y')]).merged).toEqual({
      t: [r('y', { a: '2' })],
    });
    expect(merge([r('x'), r('y')], [r('x'), r('y'), r('m')], [r('y')]).merged).toEqual({
      t: [r('y'), r('m')],
    });
  });
  it('同じ列の食い違いと、消した行の変更は選ばせる', () => {
    expect(merge([r('x')], [r('x', { a: '2' })], [r('x', { a: '3' })]).conflicts).toEqual(['t']);
    expect(merge([r('x'), r('y')], [r('y')], [r('x', { a: '3' }), r('y')]).conflicts).toEqual([
      't',
    ]);
    expect(
      merge([r('x'), r('y')], [r('y', { b: '9' })], [r('x', { a: '3' }), r('y')]).conflicts,
    ).toEqual(['t']);
  });
});
