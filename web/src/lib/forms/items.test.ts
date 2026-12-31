import { describe, expect, it } from 'vitest';
import { TEXTS } from '@/lib/texts';
import {
  addColumn,
  buildForm,
  changeType,
  deleteSection,
  dropColumn,
  emptyItem,
  itemErrors,
  itemsOfRows,
  moveRow,
  moveSection,
  moveToSection,
  newItem,
  newKey,
  orderRows,
  parseItems,
  sectionsOf,
  summaryOptions,
  type EditorSection,
  type FormItem,
} from './items';
import { fieldsOf } from './schema';

const item = (over: Partial<FormItem> & Pick<FormItem, 'key' | 'type'>): FormItem => ({
  ...emptyItem(over.key, over.type),
  title: over.key,
  ...over,
});

describe('項目から定義を作る（11-FR-05・74・75）', () => {
  it('種類ごとの定義と、必須・並び・設定を書く', () => {
    const { schema, uiSchema } = buildForm([
      item({
        key: 'q1',
        type: 'short',
        title: ' 団体名 ',
        required: true,
        prefill: 'organization.name',
      }),
      item({ key: 'q2', type: 'multi', options: ['A', '', 'B', 'A'], other: true }),
      item({ key: 'q3', type: 'rating' }),
      item({ key: 'q4', type: 'boolean', reviewerOnly: true }),
      item({ key: 'q5', type: 'table', columns: ['品名', ''] }),
      item({ key: 'q6', type: 'file', templateFileId: 'f1', description: '記入して添付' }),
    ]);
    expect(schema.required).toEqual(['q1']);
    expect(uiSchema['ui:order']).toEqual(['q1', 'q2', 'q2__other', 'q3', 'q4', 'q5', 'q6']);
    expect(schema.properties).toMatchObject({
      q1: { type: 'string', title: '団体名', 'x-prefill': 'organization.name' },
      q2: { type: 'array', items: { enum: ['A', 'B', 'その他'] } },
      q2__other: { type: 'string', title: 'q2（その他の内容）' },
      q3: { type: 'integer', minimum: 1, maximum: 5 },
      q4: { type: 'boolean', 'x-editableBy': 'reviewer' },
      q5: { items: { properties: { c0: { title: '品名' } } } },
      q6: { format: 'file-ref', templateFileId: 'f1', description: '記入して添付' },
    });
    expect(fieldsOf(schema, uiSchema, {}).map((f) => f.kind)).toEqual([
      'text',
      'multi',
      'rating',
      'boolean',
      'table',
      'file',
    ]);
  });

  it('作った定義を読み直すと、同じ項目に戻り、書き戻しても変わらない', () => {
    const items = [
      item({ key: 'q1', type: 'long', description: '説明' }),
      item({ key: 'q2', type: 'single', options: ['A', 'B'], other: true, required: true }),
      item({ key: 'q3', type: 'table', columns: ['品名', '数'] }),
      item({ key: 'q4', type: 'number' }),
      item({ key: 'q5', type: 'date' }),
    ];
    const def = buildForm(items);
    const read = parseItems(def.schema, def.uiSchema);
    expect(read.map(({ base: _, ...rest }) => rest)).toEqual(items);
    expect(buildForm(read, def)).toEqual(def);
  });
});

describe('画面で作れない定義（手で書いた JSON）を壊さない', () => {
  const schema = {
    type: 'object',
    $defs: { yen: { type: 'integer' } },
    required: ['fire', 'fuel'],
    properties: {
      code: { type: 'string', title: 'コード', pattern: '^[A-Z]+$' },
      fire: { type: 'string', title: '火気', enum: ['あり', 'なし'] },
      menu: {
        type: 'array',
        title: '品目',
        items: { type: 'object', properties: { price: { type: 'integer', title: '価格' } } },
      },
    },
    if: { properties: { fire: { const: 'あり' } } },
    then: { properties: { fuel: { type: 'string', title: '燃料' } }, required: ['fuel'] },
  };
  const uiSchema = {
    'ui:order': ['fire', 'fuel', 'menu', 'code'],
    menu: { price: { 'ui:help': '税込' } },
    code: { 'ui:title': '顧客コード' },
  };

  it('そのまま保存しても、定義は同じ', () => {
    const built = buildForm(parseItems(schema, uiSchema), { schema, uiSchema });
    expect(built.schema).toMatchObject(schema);
    expect(built.uiSchema).toEqual(uiSchema);
  });

  it('知らない形は JSON の項目にし、条件の中の項目は並びだけ持つ', () => {
    const items = parseItems(schema, uiSchema);
    expect(items.map((i) => [i.key, i.type, !!i.conditional])).toEqual([
      ['fire', 'single', false],
      ['fuel', 'json', true],
      ['menu', 'json', false],
      ['code', 'json', false],
    ]);
    expect(items[3]!.title).toBe('顧客コード');
  });

  it('見出しを直すと、ほかの制約を残したまま画面に出る', () => {
    const items = parseItems(schema, uiSchema).map((i) =>
      i.key === 'code' ? { ...i, title: '番号' } : i,
    );
    const built = buildForm(items, { schema, uiSchema });
    expect((built.schema.properties as Record<string, unknown>).code).toMatchObject({
      title: '番号',
      pattern: '^[A-Z]+$',
    });
    const code = fieldsOf(built.schema, built.uiSchema, {}).find((f) => f.key === 'code');
    expect(code?.title).toBe('番号');
  });

  it('項目を消すと、定義・並び・必須から消える', () => {
    const items = parseItems(schema, uiSchema).filter((i) => i.key !== 'fire');
    const built = buildForm(items, { schema, uiSchema });
    expect(built.schema.properties).not.toHaveProperty('fire');
    expect(built.schema.required).toEqual(['fuel']);
    expect(built.uiSchema['ui:order']).toEqual(['fuel', 'menu', 'code']);
  });
});

describe('項目の編集', () => {
  it('新しい項目の名前は、残っている項目と重ならない', () => {
    const items = [item({ key: 'q2', type: 'short' })];
    expect(newItem(items, 'long').key).toBe('q3');
  });

  it('種類を変えると、合わない設定を外す', () => {
    const changed = changeType(
      item({ key: 'q1', type: 'short', prefill: 'organization.name' }),
      'single',
    );
    expect(changed).toMatchObject({ type: 'single', prefill: '', options: ['', ''] });
  });

  it('項目名・選択肢・列がなければ直す文を返す', () => {
    expect(itemErrors(emptyItem('q1', 'single'))).toEqual([
      TEXTS.adminForm.enterItemName,
      TEXTS.adminForm.selectOneOption,
    ]);
    expect(itemErrors(item({ key: 'q1', type: 'table' }))).toEqual(['列の見出しを1つ以上入力']);
    expect(itemErrors(item({ key: 'q1', type: 'short' }))).toEqual([]);
  });
});

describe('セクション（ui:sections）', () => {
  const sections: EditorSection[] = [
    { id: 'a', title: '団体情報', description: '説明' },
    { id: 'b', title: '調理', description: '' },
  ];
  const at = (key: string, section: string, type: FormItem['type'] = 'short') => ({
    ...item({ key, type }),
    section,
  });

  it('セクションの順に項目を並べ、読み直すと同じ所属に戻る', () => {
    const items = [at('q1', 'b'), at('q2', 'a'), at('q3', 'a', 'long')];
    const def = buildForm(items, undefined, sections);
    expect(def.uiSchema['ui:order']).toEqual(['q2', 'q3', 'q1']);
    expect(def.uiSchema['ui:sections']).toEqual([
      { id: 'a', title: '団体情報', description: '説明', keys: ['q2', 'q3'] },
      { id: 'b', title: '調理', description: '', keys: ['q1'] },
    ]);
    const read = parseItems(def.schema, def.uiSchema);
    expect(read.map((i) => [i.key, i.section])).toEqual([
      ['q2', 'a'],
      ['q3', 'a'],
      ['q1', 'b'],
    ]);
    expect(sectionsOf(def.uiSchema)).toEqual(sections);
    expect(buildForm(read, def, sectionsOf(def.uiSchema))).toEqual(def);
  });

  it('セクションがなければ ui:sections を書かず、古い並びのまま', () => {
    const def = buildForm([at('q1', ''), at('q2', '')]);
    expect(def.uiSchema).toEqual({ 'ui:order': ['q1', 'q2'] });
  });

  it('項目を別のセクションへ移すと、移した先の最後に入る', () => {
    const items = [at('q1', 'a'), at('q2', 'a'), at('q3', 'b')];
    const moved = moveToSection(items, 1, 'b', sections);
    expect(moved.map((i) => [i.key, i.section])).toEqual([
      ['q1', 'a'],
      ['q3', 'b'],
      ['q2', 'b'],
    ]);
  });

  it('セクションを消すと、項目は前のセクションへ（最初なら次へ）移る', () => {
    const items = [at('q1', 'a'), at('q2', 'b'), at('q3', 'b')];
    const back = deleteSection(items, sections, 'b');
    expect(back.items.map((i) => i.section)).toEqual(['a', 'a', 'a']);
    expect(back.sections.map((s) => s.id)).toEqual(['a']);
    const front = deleteSection(items, sections, 'a');
    expect(front.items.map((i) => i.section)).toEqual(['b', 'b', 'b']);
  });

  it('セクションを上下に動かすと、項目の並びもその順に合う', () => {
    const items = [at('q1', 'a'), at('q2', 'b')];
    const r = moveSection(items, sections, 'b', -1);
    expect(r.sections.map((s) => s.id)).toEqual(['b', 'a']);
    expect(r.items.map((i) => i.key)).toEqual(['q2', 'q1']);
  });
});

describe('公開後に足す項目の名前', () => {
  it('未公開の版は q 番号、公開した版は q_ と乱数で、昔の名前と重ならない', () => {
    expect(newKey([item({ key: 'q1', type: 'short' })], false)).toBe('q2');
    const seq = ['deadbeef', 'cafebabe'];
    expect(newKey([], true, ['q_deadbeef'], () => seq.shift()!)).toBe('q_cafebabe');
    expect(newKey([], true)).toMatch(/^q_[0-9a-f]{8}$/);
    expect(newItem([], 'short', { published: true }).key).toMatch(/^q_[0-9a-f]{8}$/);
  });
});

/** 表（q1）の列の名前（id を含む） */
const columnNames = (schema: unknown): string[] =>
  Object.keys(
    (schema as { properties: Record<string, { items: { properties: object } }> }).properties.q1!
      .items.properties,
  );

describe('表の要約（ui:summary）と列の名前', () => {
  const table = (over: Partial<FormItem>): FormItem => ({
    ...item({ key: 'q1', type: 'table', columns: ['品名', '数', '備考'] }),
    columnKeys: ['c0', 'c1', 'c2'],
    ...over,
  });

  it('要約の列は、並びの順に書き、読み直せる。空なら鍵を消す', () => {
    const def = buildForm([table({ summary: ['c2', 'c0'] })]);
    expect(def.uiSchema.q1).toMatchObject({ 'ui:summary': ['c2', 'c0'] });
    const read = parseItems(def.schema, def.uiSchema);
    expect(read[0]).toMatchObject({ type: 'table', summary: ['c2', 'c0'] });
    const none = buildForm([table({ summary: [] })]);
    expect(none.uiSchema.q1).toBeUndefined();
  });

  it('列を消すと、要約からも外れ、残る列の名前は変わらない', () => {
    const cut = dropColumn(table({ summary: ['c0', 'c2'] }), 0);
    expect(cut.columnKeys).toEqual(['c1', 'c2']);
    expect(cut.summary).toEqual(['c2']);
    const def = buildForm([cut]);
    expect(Object.keys(def.schema.properties as object)).toEqual(['q1']);
    expect(columnNames(def.schema)).toEqual(['id', 'c1', 'c2']);
  });

  it('公開した版の列は元の名前を保ち、足す列は昔より大きい番号になる', () => {
    const published = {
      type: 'object',
      properties: {
        q1: {
          type: 'array',
          items: {
            type: 'object',
            properties: {
              id: { type: 'string', format: 'uuid' },
              c0: { type: 'string', title: '品名', maxLength: 200 },
              c2: { type: 'string', title: '備考', maxLength: 200 },
            },
          },
        },
      },
    };
    const [read] = parseItems(published, {});
    expect(read!.columnKeys).toEqual(['c0', 'c2']);
    const added = addColumn(read!);
    const grown = buildForm([{ ...added, columns: [...added.columns.slice(0, -1), '賞味期限'] }], {
      schema: published,
      uiSchema: {},
    });
    expect(columnNames(grown.schema)).toEqual(['id', 'c0', 'c2', 'c3']);
  });

  it('画面で作れない表（object の配列）も、要約の列を選べる', () => {
    const schema = {
      type: 'object',
      properties: {
        suppliers: {
          type: 'array',
          items: {
            type: 'object',
            required: ['shop'],
            properties: {
              id: { type: 'string', format: 'uuid' },
              shop: { type: 'string', title: '店舗名' },
              date1: { type: 'string', format: 'date', title: '納品日' },
            },
          },
        },
      },
    };
    const uiSchema = { suppliers: { 'ui:summary': ['date1', 'shop'] } };
    const [read] = parseItems(schema, uiSchema);
    expect(read!.type).toBe('json');
    expect(read!.summary).toEqual(['date1', 'shop']);
    expect(summaryOptions(read!)).toEqual([
      { key: 'shop', label: '店舗名' },
      { key: 'date1', label: '納品日' },
    ]);
    expect(buildForm([read!], { schema, uiSchema }).uiSchema).toMatchObject(uiSchema);
  });
});

it('公開した版で足す列は、前に消した列の名前と重ならない', () => {
  const item = { ...emptyItem('t', 'table'), columns: ['A'], columnKeys: ['c0'] };
  const n = Number(addColumn(item, true).columnKeys[1]!.slice(1));
  expect(n).toBeGreaterThan(1_000_000);
  expect(addColumn(item).columnKeys[1]).toBe('c1');
});

describe('並べ替え（セクションの見出しをはさんだ一列）', () => {
  const sections: EditorSection[] = [
    { id: 's1', title: '団体', description: '' },
    { id: 's2', title: '調理', description: '' },
  ];
  const items = [
    item({ key: 'a', type: 'short', section: 's1' }),
    item({ key: 'b', type: 'short', section: 's1' }),
    item({ key: 'c', type: 'short', section: 's2' }),
  ];
  const at = (list: FormItem[]) => list.map((i) => `${i.section}:${i.key}`);
  const move = (id: string, over: string) =>
    at(itemsOfRows(moveRow(orderRows(items, sections), id, over)));

  it('見出しと項目を並べ、戻しても変わらない', () => {
    const rows = orderRows(items, sections);
    expect(rows.map((r) => r.id)).toEqual([
      'section:s1',
      'item:a',
      'item:b',
      'section:s2',
      'item:c',
    ]);
    expect(itemsOfRows(rows)).toEqual(items);
  });

  it('見出しをまたぐと、所属が変わる', () => {
    expect(move('item:a', 'item:c')).toEqual(['s1:b', 's2:c', 's2:a']);
    expect(move('item:c', 'item:a')).toEqual(['s1:c', 's1:a', 's1:b']);
    expect(move('item:b', 'section:s2')).toEqual(['s1:a', 's2:b', 's2:c']);
    expect(move('item:c', 'section:s2')).toEqual(['s1:a', 's1:b', 's1:c']);
  });

  it('最初の見出しより前に置くと、最初のセクションの先頭になる', () => {
    expect(move('item:c', 'section:s1')).toEqual(['s1:c', 's1:a', 's1:b']);
  });

  it('セクションがなければ、項目だけを並べる', () => {
    const flat = items.map((i) => ({ ...i, section: '' }));
    const rows = orderRows(flat, []);
    expect(at(itemsOfRows(moveRow(rows, 'item:c', 'item:a')))).toEqual([':c', ':a', ':b']);
  });
});
