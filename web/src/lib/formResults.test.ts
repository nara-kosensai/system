import { describe, expect, it } from 'vitest';
import { resultFields, resultFilterOf, resultQuery, type Tally } from './formResults';
import { buildForm, emptyItem, type FormItem } from './forms/items';

const q = (over: Partial<FormItem> & Pick<FormItem, 'key' | 'type'>): FormItem => ({
  ...emptyItem(over.key, over.type),
  ...over,
});

describe('絞り込みの URL（11-FR-76）', () => {
  it('往復できる', () => {
    const f = { kind: 'shop' as const, answered: 'yes' as const, ownerDepartmentId: '' };
    expect(resultQuery(f)).toBe('?participation_kind=shop&answered=true');
    expect(resultFilterOf(resultQuery(f))).toEqual(f);
    expect(resultQuery({ kind: '', answered: 'all', ownerDepartmentId: '' })).toBe('');
    expect(resultFilterOf('?answered=false')).toEqual({
      kind: '',
      answered: 'no',
      ownerDepartmentId: '',
    });
  });

  it('所管部門で絞り、不正な id は問わないにする（11-FR-76）', () => {
    const id = '0190a1b2-c3d4-4e5f-8a6b-7c8d9e0f1a2b';
    const f = { kind: '' as const, answered: 'all' as const, ownerDepartmentId: id };
    expect(resultQuery(f)).toBe(`?ownerDepartmentId=${id}`);
    expect(resultFilterOf(resultQuery(f))).toEqual(f);
    expect(resultFilterOf('?ownerDepartmentId=drop%20table').ownerDepartmentId).toBe('');
  });

  it('不正な値は「問わない」にする', () => {
    expect(resultFilterOf('?participation_kind=x&answered=maybe')).toEqual({
      kind: '',
      answered: 'all',
      ownerDepartmentId: '',
    });
  });
});

describe('集計の表示（11-FR-76）', () => {
  const schema = buildForm([
    q({ key: 'q1', type: 'single', title: '区分', options: ['A', 'B', 'C'], other: true }),
    q({ key: 'q2', type: 'rating', title: '満足度' }),
    q({ key: 'q3', type: 'number', title: '人数' }),
    q({ key: 'q4', type: 'long', title: '感想' }),
  ]).schema;

  it('選択肢は様式の順に、答えのない選択肢も 0 件で出す。その他の自由記述は親の直後', () => {
    const tallies: Tally[] = [
      { field: 'q1', counts: { C: 2, A: 1 }, answers: 3 },
      { field: 'q1__other', texts: ['新しい'], answers: 1 },
      { field: 'q2', counts: { '5': 2, '3': 1 }, answers: 3 },
      { field: 'q3', sum: 10, numbers: 4, answers: 4 },
      { field: 'q4', texts: ['よかった', '高い'], answers: 2 },
    ];
    const fields = resultFields(schema, tallies);
    expect(fields.map((f) => f.key)).toEqual(['q1', 'q1__other', 'q2', 'q3', 'q4']);
    const q1 = fields[0]!;
    expect(q1.kind).toBe('choice');
    expect(q1.bars.map((b) => [b.label, b.count])).toEqual([
      ['A', 1],
      ['B', 0],
      ['C', 2],
      ['その他', 0],
    ]);
    expect(q1.bars[2]!.percent).toBe(66.7);
    expect(fields[1]!.texts).toEqual(['新しい']);
    const rating = fields[2]!;
    expect(rating.kind).toBe('rating');
    expect(rating.bars.map((b) => b.label)).toEqual(['1', '2', '3', '4', '5']);
    expect(rating.bars[4]).toMatchObject({ count: 2, percent: 66.7 });
    expect(fields[3]).toMatchObject({ kind: 'number', sum: 10, average: 2.5 });
    expect(fields[4]!.texts).toEqual(['よかった', '高い']);
  });

  it('はい・いいえは件数の棒にする', () => {
    const s = buildForm([q({ key: 'b', type: 'boolean', title: '参加' })]).schema;
    const [f] = resultFields(s, [{ field: 'b', counts: { true: 3, false: 1 }, answers: 4 }]);
    expect(f!.bars.map((b) => [b.label, b.count])).toEqual([
      ['はい', 3],
      ['いいえ', 1],
    ]);
  });

  it('答えがなければ割合は 0', () => {
    const q1 = resultFields(schema, [])[0]!;
    expect(q1.answers).toBe(0);
    expect(q1.bars.every((b) => b.percent === 0)).toBe(true);
  });
});
