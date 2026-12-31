import { describe, expect, it } from 'vitest';
import { differingKeys, mergeChoices } from './ConflictPicker';
import { parseJsonObject } from './JsonPayloadEditor';

// 版が食い違ったときの選ばせ方（11-FR-20）。食い違う項目だけを選ばせ、そろえた内容を保存する。
describe('版の食い違いの選択（11-FR-20）', () => {
  const mine = { title: '自分の店', place: 'A館', note: '消す前' };
  const server = { title: '相手の店', place: 'A館', owner: '田中' };

  it('食い違う項目だけを並びの順に出す', () => {
    expect(differingKeys(mine, server)).toEqual(['title', 'note', 'owner']);
  });

  it('既定は自分の内容。相手を選んだ項目は相手の値になり、そろっている項目は相手のまま', () => {
    expect(mergeChoices(mine, server, {})).toEqual({
      title: '自分の店',
      place: 'A館',
      note: '消す前',
    });
    // owner は自分の側にないので、既定の「自分」で外れる
    expect(mergeChoices(mine, server, { title: 'server' })).toEqual({
      title: '相手の店',
      place: 'A館',
      note: '消す前',
    });
  });

  it('自分の側に値がない項目（消した項目）は、自分を選べば結果から外す', () => {
    const merged = mergeChoices({ title: 'x' }, { title: 'y', owner: '田中' }, {});
    expect(merged).toEqual({ title: 'x' });
    expect(merged).not.toHaveProperty('owner');
  });

  it('全部を相手にすれば、相手の内容を読むのと同じ', () => {
    const all = Object.fromEntries(differingKeys(mine, server).map((k) => [k, 'server' as const]));
    expect(mergeChoices(mine, server, all)).toEqual(server);
  });
});

describe('専用画面の JSON（11-FR-01）', () => {
  it('オブジェクトだけを読み、配列・数・壊れた文字列は null', () => {
    expect(parseJsonObject('{"a":1}')).toEqual({ a: 1 });
    expect(parseJsonObject('[1]')).toBeNull();
    expect(parseJsonObject('3')).toBeNull();
    expect(parseJsonObject('{"a":')).toBeNull();
    expect(parseJsonObject('null')).toBeNull();
  });
});
