import { describe, expect, it } from 'vitest';
import { matches } from './conditions';
import {
  effectiveOf,
  addRow,
  asNode,
  fieldsOf,
  fileIdsOf,
  getIn,
  hasOther,
  kindOf,
  OTHER_SUFFIX,
  OTHER_VALUE,
  optionsOf,
  orderKeys,
  pointerOf,
  pruneForSend,
  removeIndex,
  setIn,
  titleOfPointer,
} from './schema';

const FILE = '11111111-1111-4111-8111-111111111111';

const schema = {
  type: 'object',
  required: ['name'],
  properties: {
    name: { type: 'string', title: '団体名', maxLength: 50 },
    kind: { type: 'string', enum: ['a', 'b'] },
    rating: { type: 'integer', minimum: 1, maximum: 5, title: '満足度' },
    choice: { type: 'string', enum: ['yes', 'no', OTHER_VALUE] },
    multi: { type: 'array', uniqueItems: true, items: { type: 'string', enum: ['x', 'y'] } },
    members: {
      type: 'array',
      items: {
        type: 'object',
        properties: { id: { type: 'string' }, name: { type: 'string' } },
        required: ['name'],
      },
    },
    file: { type: 'string', format: 'file-ref', title: '添付', templateFileId: 'tpl' },
    secret: { type: 'string', 'x-sensitive': true },
    review: { type: 'string', 'x-editableBy': 'reviewer' },
    date: { type: 'string', format: 'date' },
  },
  if: { properties: { kind: { const: 'b' } }, required: ['kind'] },
  then: {
    properties: { detail: { type: 'string', title: '詳細' } },
    required: ['detail'],
  },
  allOf: [{ properties: { note: { type: 'string', title: '補足' } } }],
};

describe('conditions.matches', () => {
  it('const / enum / required / 型', () => {
    expect(matches({ const: 'b' }, 'b')).toBe(true);
    expect(matches({ enum: ['a'] }, 'b')).toBe(false);
    expect(matches({ type: 'object', required: ['k'] }, {})).toBe(false);
    expect(matches({ type: 'integer' }, 1.5)).toBe(false);
    expect(matches({ type: 'number' }, 1.5)).toBe(true);
  });

  it('not / oneOf / 数の範囲 / uniqueItems', () => {
    expect(matches({ not: { const: 1 } }, 1)).toBe(false);
    expect(matches({ oneOf: [{ const: 1 }, { type: 'number' }] }, 1)).toBe(false);
    expect(matches({ minimum: 2 }, 1)).toBe(false);
    expect(matches({ uniqueItems: true }, ['a', 'a'])).toBe(false);
  });

  it('pattern は見ない（サーバーに任せる）', () => {
    expect(matches({ pattern: '^[0-9]+$' }, 'abc')).toBe(true);
  });
});

describe('effectiveOf 条件（if/then/else と allOf）', () => {
  it('値に合う if の then だけが効く', () => {
    const plain = fieldsOf(schema, {}, { kind: 'a' }).map((f) => f.key);
    expect(plain).not.toContain('detail');
    expect(plain).toContain('note');
    const b = fieldsOf(schema, {}, { kind: 'b' });
    const detail = b.find((f) => f.key === 'detail');
    expect(detail?.title).toBe('詳細');
    expect(detail?.required).toBe(true);
  });

  it('基本の定義の必須は、条件に関係なく必須', () => {
    const name = fieldsOf(schema, {}, {}).find((f) => f.key === 'name');
    expect(name?.required).toBe(true);
  });
});

describe('fieldsOf と種類', () => {
  it('種類を判定する', () => {
    const kinds = Object.fromEntries(fieldsOf(schema, {}, {}).map((f) => [f.key, f.kind]));
    expect(kinds).toMatchObject({
      name: 'text',
      kind: 'choice',
      rating: 'number',
      choice: 'choice',
      multi: 'multi',
      members: 'table',
      file: 'file',
      date: 'date',
      secret: 'text',
    });
  });

  it('段階評価は ui:widget rating のときだけ', () => {
    const f = fieldsOf(schema, { rating: { 'ui:widget': 'rating' } }, {}).find(
      (x) => x.key === 'rating',
    );
    expect(f?.kind).toBe('rating');
    expect(f?.min).toBe(1);
    expect(f?.max).toBe(5);
  });

  it('ui:order の並びと、"*" の位置', () => {
    expect(orderKeys(['a', 'b', 'c'], ['c', 'a'])).toEqual(['c', 'a', 'b']);
    expect(orderKeys(['a', 'b', 'c'], ['c', '*'])).toEqual(['c', 'a', 'b']);
    expect(orderKeys(['a', 'b'], undefined)).toEqual(['a', 'b']);
  });

  it('x-editableBy: reviewer の印。x-sensitive は無視し、ふつうの項目として扱う', () => {
    const fields = fieldsOf(schema, {}, {});
    expect(fields.find((f) => f.key === 'review')?.reviewerOnly).toBe(true);
    const secret = fields.find((f) => f.key === 'secret');
    expect(secret?.kind).toBe('text');
    expect(secret && 'sensitive' in secret).toBe(false);
  });

  it('ui:title・ui:help は UI が優先', () => {
    const f = fieldsOf(
      schema,
      { name: { 'ui:title': '団体の名前', 'ui:help': '正式名' } },
      {},
    ).find((x) => x.key === 'name');
    expect(f?.title).toBe('団体の名前');
    expect(f?.help).toBe('正式名');
  });
});

describe('選択肢と「その他」', () => {
  it('ui:other で「その他」を末尾に足す（enum に無ければ）', () => {
    const node = { type: 'string', enum: ['a', 'b'] };
    expect(optionsOf(node, {}).map((o) => o.value)).toEqual(['a', 'b']);
    expect(optionsOf(node, { 'ui:other': true }).map((o) => o.value)).toEqual([
      'a',
      'b',
      OTHER_VALUE,
    ]);
  });

  it('oneOf の const と title を選択肢にする', () => {
    const node = {
      oneOf: [
        { const: 1, title: '一' },
        { const: 2, title: '二' },
      ],
    };
    expect(optionsOf(node, {})).toEqual([
      { value: '1', label: '一' },
      { value: '2', label: '二' },
    ]);
  });

  it('hasOther は単一・複数の両方を見る', () => {
    expect(hasOther(OTHER_VALUE)).toBe(true);
    expect(hasOther(['x', OTHER_VALUE])).toBe(true);
    expect(hasOther(['x'])).toBe(false);
  });
});

describe('値の読み書き', () => {
  it('setIn は不変で、undefined は項目を消す', () => {
    const v = { a: { b: 1 }, c: 2 };
    const next = setIn(v, ['a', 'b'], undefined) as Record<string, unknown>;
    expect(v).toEqual({ a: { b: 1 }, c: 2 });
    expect(next).toEqual({ a: {}, c: 2 });
  });

  it('prototype のキーは書き込まない', () => {
    const next = setIn({}, ['__proto__'], { polluted: true }) as Record<string, unknown>;
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
    expect(Object.getPrototypeOf(next)).toBe(Object.prototype);
  });

  it('行を足すとき、id のある項目なら id を入れ、行を消せる', () => {
    const v = addRow({ members: [] }, ['members'], schema.properties.members.items);
    const rows = getIn(v, ['members']) as { id: string }[];
    expect(rows).toHaveLength(1);
    expect(rows[0]!.id).toMatch(
      /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
    );
    expect(getIn(removeIndex(v, ['members'], 0), ['members'])).toEqual([]);
  });

  it('pointer は RFC 6901 の書き方', () => {
    expect(pointerOf(['members', 0, 'name'])).toBe('/members/0/name');
    expect(pointerOf(['a/b', 'c~d'])).toBe('/a~1b/c~0d');
    expect(pointerOf([])).toBe('');
  });
});

describe('送る値', () => {
  it('今効いていない項目・審査者の項目・様式にない鍵は送らない', () => {
    const data = {
      name: '団体',
      kind: 'a',
      detail: '隠れた値',
      review: '審査者の値',
      stray: 'x',
      members: [{ id: 'm1', name: '太郎', extra: 'y' }],
    };
    const sent = pruneForSend(schema, data) as Record<string, unknown>;
    expect(sent).toEqual({ name: '団体', kind: 'a', members: [{ id: 'm1', name: '太郎' }] });
  });

  it('null は送らない（消す指定の仕組みはない）', () => {
    expect(pruneForSend(schema, { secret: null })).toEqual({});
    expect(pruneForSend(schema, {})).toEqual({});
  });

  it('「その他」の自由記述は、その他が選ばれているときだけ送る', () => {
    const s = { type: 'object', properties: { c: { type: 'string', enum: ['a', OTHER_VALUE] } } };
    const keep = pruneForSend(s, { c: OTHER_VALUE, [`c${OTHER_SUFFIX}`]: '自由' });
    const drop = pruneForSend(s, { c: 'a', [`c${OTHER_SUFFIX}`]: '自由' });
    expect(keep).toEqual({ c: OTHER_VALUE, [`c${OTHER_SUFFIX}`]: '自由' });
    expect(drop).toEqual({ c: 'a' });
  });

  it('添付の id は値の中の全部を集める（隠れた項目の分は入らない）', () => {
    const data = { file: FILE, members: [] };
    expect(fileIdsOf(schema, data)).toEqual([FILE]);
    expect(fileIdsOf(schema, { kind: 'a' })).toEqual([]);
  });

  it('kindOf は file-ref を最優先する', () => {
    expect(kindOf({ type: 'string', format: 'file-ref' }, {})).toBe('file');
  });
});

describe('titleOfPointer（差分の見出し）', () => {
  it('入れ子の見出しを / でつなぐ。知らない所は鍵のまま', () => {
    expect(titleOfPointer(schema, '/rating')).toBe('満足度');
    expect(titleOfPointer(schema, '/members/0/name')).toBe('members / name');
    expect(titleOfPointer(schema, '/nope/x')).toBe('nope / x');
  });
});

describe('行の id', () => {
  it('行の中の id は画面に出さず、送る値には残す', () => {
    const rowsField = fieldsOf(schema, {}, { members: [{ id: 'm1', name: '太郎' }] }).find(
      (f) => f.key === 'members',
    );
    const row = fieldsOf(asNode(schema.properties.members.items), {}, { id: 'm1', name: '太郎' }, [
      ...(rowsField?.path ?? []),
      0,
    ]);
    expect(row.map((f) => f.key)).toEqual(['name']);
    expect(pruneForSend(schema, { members: [{ id: 'm1', name: '太郎' }] })).toEqual({
      members: [{ id: 'm1', name: '太郎' }],
    });
  });
});

describe('連なる条件', () => {
  it('隠れた項目に残った値では、その先の項目を出さない', () => {
    const node = {
      type: 'object',
      properties: { a: { type: 'boolean' } },
      allOf: [
        {
          if: { properties: { a: { const: true } }, required: ['a'] },
          then: { properties: { b: { type: 'string' } } },
        },
        {
          if: { properties: { b: { const: 'x' } }, required: ['b'] },
          then: { properties: { c: { type: 'string' } }, required: ['c'] },
        },
      ],
    };
    expect([...effectiveOf(node, { a: true, b: 'x' }).properties.keys()]).toEqual(['a', 'b', 'c']);
    expect([...effectiveOf(node, { a: false, b: 'x' }).properties.keys()]).toEqual(['a']);
  });
});
