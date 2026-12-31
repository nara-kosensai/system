import { describe, expect, it } from 'vitest';
import { asNode, fieldsOf, summaryKeysOf } from './schema';
import { pageIndexOf, pagesOf, requiredDone } from './sections';

const schema = {
  type: 'object',
  properties: {
    name: { type: 'string', title: '団体名' },
    note: { type: 'string', title: '補足' },
    rows: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          id: { type: 'string' },
          a: { type: 'string', title: 'A' },
          b: { type: 'string', title: 'B' },
          c: { type: 'string', title: 'C' },
          d: { type: 'string', title: 'D' },
        },
      },
    },
  },
};

const ui = {
  'ui:sections': [
    { id: 's1', title: '団体情報', description: '', keys: ['name'] },
    { id: 's2', title: '調理方法', description: '', keys: ['note'] },
  ],
};

describe('summaryKeysOf（表の行の要約の列）', () => {
  it('ui:summary の並びどおりに出す（存在しない名前・id は除く）', () => {
    const ui2 = { rows: { 'ui:summary': ['d', 'nope', 'id', 'b'] } };
    expect(summaryKeysOf(asNode(schema.properties.rows), ui2.rows)).toEqual(['d', 'b']);
  });

  it('省略・空なら、行の並びの先頭3列（id を除く）', () => {
    expect(summaryKeysOf(asNode(schema.properties.rows), {})).toEqual(['a', 'b', 'c']);
    expect(summaryKeysOf(asNode(schema.properties.rows), { 'ui:summary': [] })).toEqual([
      'a',
      'b',
      'c',
    ]);
  });
});

describe('pagesOf / requiredDone（セクションのページ）', () => {
  it('セクションがなければ、全体で1ページ', () => {
    const fields = fieldsOf(asNode(schema), {}, {});
    const pages = pagesOf({}, fields);
    expect(pages).toHaveLength(1);
    expect(pages[0]!.fields.map((f) => f.key)).toEqual(['name', 'note', 'rows']);
  });

  it('セクションごとに分け、どこにも属さない項目は最後のセクションのページに置く', () => {
    const fields = fieldsOf(asNode(schema), ui, {});
    const pages = pagesOf(ui, fields);
    expect(pages.map((p) => p.title)).toEqual(['団体情報', '調理方法']);
    expect(pages[1]!.fields.map((f) => f.key)).toEqual(['note', 'rows']);
    expect(pageIndexOf(pages, '/note')).toBe(1);
  });

  it('必須の項目が埋まったページだけ「済み」になる', () => {
    const s = {
      type: 'object',
      required: ['name'],
      properties: { name: { type: 'string' }, note: { type: 'string' } },
    };
    const fields = fieldsOf(asNode(s), ui, {});
    const pages = pagesOf(ui, fields);
    expect(requiredDone(pages[0]!.fields, {})).toBe(false);
    expect(requiredDone(pages[0]!.fields, { name: '東部高校' })).toBe(true);
    expect(requiredDone(pages[1]!.fields, {})).toBe(true);
  });
});
