/**
 * フォームの項目の一覧と、様式の定義（JSON Schema と UI Schema）の行き来（SPEC-11 11-FR-05・74・75）。純粋な関数だけ。
 * 読んだ定義のうち画面で直せない部分（条件・細かい制約・知らない形の項目）は base に持ち、書き戻すときにそのまま残す。
 * セクション（ui:sections）は項目ごとの section（id）と、セクションの一覧（EditorSection）で持つ。
 */
import {
  asNode,
  itemUiOf,
  kindOf,
  orderKeys,
  OTHER_SUFFIX,
  OTHER_VALUE,
  type Node,
  type Ui,
} from './schema';
import { parseSections } from './sections';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsItems;

/** 項目の種類。追加のボタンに並べる順 */
export type ItemType =
  | 'short'
  | 'long'
  | 'single'
  | 'multi'
  | 'number'
  | 'date'
  | 'boolean'
  | 'rating'
  | 'file'
  | 'table';

export const ITEM_TYPE_LABELS: Record<ItemType, string> = {
  short: T.itemTypeShort,
  long: T.itemTypeLong,
  single: T.itemTypeSingle,
  multi: T.itemTypeMulti,
  number: T.itemTypeNumber,
  date: TEXTS.common.date,
  boolean: T.itemTypeBoolean,
  rating: T.itemTypeRating,
  file: T.itemTypeFile,
  table: T.itemTypeTable,
};
export const ITEM_TYPES = Object.keys(ITEM_TYPE_LABELS) as ItemType[];

/** 表の列の数の上限（画面が広がりすぎないように） */
export const TABLE_MAX_COLUMNS = 6;
/** 段階評価の範囲（1〜5。11-FR-74） */
export const RATING_MIN = 1;
export const RATING_MAX = 5;
/** 「その他」の自由記述の上限（字数） */
const OTHER_MAX = 200;
const SHORT_MAX = 100;
const LONG_MAX = 1000;
export const OTHER_LABEL_SUFFIX = T.otherContentSuffix;
/** 表の列の名前（c0・c1…。並びは番号の順） */
const COLUMN_KEY = /^c(\d+)$/;

/** 台帳から自動で入れる値（x-prefill。サーバーの PrefillPaths と同じ。11-FR-03） */
export const PREFILL_OPTIONS: { value: string; label: string }[] = [
  { value: 'organization.name', label: T.prefillOptionsOrganizationName },
  { value: 'participation.name', label: T.prefillOptionsParticipationName },
  { value: 'participation.location', label: T.prefillOptionsParticipationLocation },
  { value: 'participation.customerCode', label: T.prefillOptionsParticipationCustomerCode },
  { value: 'representative.name', label: T.prefillOptionsRepresentativeName },
  { value: 'members.names', label: T.prefillOptionsMembersNames },
];

/** セクション（画面の編集用。ui:sections の id・見出し・説明。項目の名前は項目の側が持つ） */
export type EditorSection = { id: string; title: string; description: string };

/** 編集画面の一つの項目 */
export type FormItem = {
  /** 項目の名前（JSON Schema のプロパティ名。作るときに決め、並べ替えても変えない） */
  key: string;
  /** json は、画面では中身を直せない形（見出し・説明・必須・並びだけ直せる） */
  type: ItemType | 'json';
  title: string;
  description: string;
  required: boolean;
  /** 選択肢（1行に1つ。空の行は捨てる） */
  options: string[];
  /** 選択肢に「その他」（自由記述）を付ける */
  other: boolean;
  /** 表の列の見出し（空は捨てる）。columnKeys と同じ並び */
  columns: string[];
  /** 表の列の名前（プロパティ名）。公開した版の列は元の名前を保つ（回答の値がずれないように） */
  columnKeys: string[];
  /** 要約に出す列・項目の名前（ui:summary。並びは表示の順。空は既定の3列） */
  summary: string[];
  /** 入っているセクションの id（セクションがないフォームは空）。並びはセクションの順 */
  section: string;
  /** 審査者だけが書く項目（x-editableBy） */
  reviewerOnly: boolean;
  /** 台帳から自動で入れる値（x-prefill）。空なら入れない */
  prefill: string;
  /** 記入してもらう雛形のファイル（templateFileId）。空ならなし */
  templateFileId: string;
  /** 読んだときの定義（書き戻すときの土台） */
  base?: { type: FormItem['type']; node: Node; ui: Ui; other?: Node };
  /** 条件（if/then）の中で決まる項目。ここでは並びだけ持つ */
  conditional?: boolean;
};

export const emptyItem = (key: string, type: FormItem['type']): FormItem => ({
  key,
  type,
  title: '',
  description: '',
  required: false,
  options: type === 'single' || type === 'multi' ? ['', ''] : [],
  other: false,
  columns: type === 'table' ? ['', ''] : [],
  columnKeys: type === 'table' ? ['c0', 'c1'] : [],
  summary: [],
  section: '',
  reviewerOnly: false,
  prefill: '',
  templateFileId: '',
});

export const hasOptions = (t: FormItem['type']) => t === 'single' || t === 'multi';
export const canPrefill = (t: FormItem['type']) => t === 'short' || t === 'long';

/** 乱数の 8 桁の16進（crypto.getRandomValues）。公開後に足す項目の名前に使う */
export function randomHex(): string {
  const bytes = new Uint8Array(4);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/**
 * 新しい項目の名前。未公開の版は q1・q2…（使っていない番号）。
 * 公開した版は q_ + 乱数 8 桁で、今の項目と昔の版の名前（avoid）と重ならないようにする。
 */
export function newKey(
  items: FormItem[],
  published: boolean,
  avoid: Iterable<string> = [],
  random: () => string = randomHex,
): string {
  const used = new Set<string>([...items.map((i) => i.key), ...avoid]);
  if (published) {
    let key = `q_${random()}`;
    while (used.has(key) || used.has(`${key}${OTHER_SUFFIX}`)) key = `q_${random()}`;
    return key;
  }
  let n = items.length + 1;
  while (used.has(`q${n}`) || used.has(`q${n}${OTHER_SUFFIX}`)) n++;
  return `q${n}`;
}

/** 新しい項目（名前は newKey で決める） */
export function newItem(
  items: FormItem[],
  type: ItemType,
  opts: { section?: string; published?: boolean; avoid?: Iterable<string> } = {},
): FormItem {
  return {
    ...emptyItem(newKey(items, opts.published ?? false, opts.avoid), type),
    section: opts.section ?? '',
  };
}

/** 種類を変える。種類に合わない設定は外す */
export function changeType(item: FormItem, type: ItemType): FormItem {
  return {
    ...item,
    type,
    options: hasOptions(type) && item.options.length === 0 ? ['', ''] : item.options,
    other: hasOptions(type) && item.other,
    columns: type === 'table' && item.columns.length === 0 ? ['', ''] : item.columns,
    columnKeys:
      type === 'table' && item.columnKeys.length === 0
        ? item.columns.map((_, n) => `c${n}`)
        : item.columnKeys,
    summary: type === 'table' ? item.summary : [],
    prefill: canPrefill(type) ? item.prefill : '',
    templateFileId: type === 'file' ? item.templateFileId : '',
  };
}

/** 空の行を捨て、重複を除く（選択肢・表の列） */
export function cleanLines(lines: string[]): string[] {
  const out: string[] = [];
  for (const raw of lines) {
    const s = raw.trim();
    if (s && !out.includes(s)) out.push(s);
  }
  return out;
}

/**
 * 表の次の列の名前（今の列と、読んだ定義の列より大きい番号）。
 * 公開した版では、前に消した列の番号を画面から知れないので、時刻（秒）を下限にして重ならないようにする。
 */
export function nextColumnKey(item: FormItem, published = false): string {
  const props = asNode(asNode(item.base?.node).items).properties;
  const names = [...item.columnKeys, ...Object.keys(asNode(props))];
  const max = names.reduce((m, k) => {
    const n = COLUMN_KEY.exec(k);
    return n ? Math.max(m, Number(n[1])) : m;
  }, -1);
  return `c${Math.max(max + 1, published ? Math.floor(Date.now() / 1000) : 0)}`;
}

/** 表に列を足す（列の名前も一緒に） */
export function addColumn(item: FormItem, published = false): FormItem {
  const key = nextColumnKey(item, published);
  return { ...item, columns: [...item.columns, ''], columnKeys: [...item.columnKeys, key] };
}

/** 表の列を消す。要約からも外す（ほかの列の名前は変えない） */
export function dropColumn(item: FormItem, index: number): FormItem {
  const gone = item.columnKeys[index];
  return {
    ...item,
    columns: item.columns.filter((_, n) => n !== index),
    columnKeys: item.columnKeys.filter((_, n) => n !== index),
    summary: item.summary.filter((k) => k !== gone),
  };
}

/** 公開前に直すもの（空なら有効）。画面は項目の下に出す */
export function itemErrors(i: FormItem): string[] {
  if (i.conditional) return [];
  const errs: string[] = [];
  if (!i.title.trim()) errs.push(TEXTS.adminForm.enterItemName);
  if (hasOptions(i.type) && cleanLines(i.options).length === 0)
    errs.push(TEXTS.adminForm.selectOneOption);
  if (i.type === 'table') {
    const n = cleanLines(i.columns).length;
    if (n === 0) errs.push(T.columnHeaderRequired);
    if (n > TABLE_MAX_COLUMNS) errs.push(T.maxColumnsError(TABLE_MAX_COLUMNS));
  }
  return errs;
}

// ───────── 要約に出す列 ─────────

/**
 * 要約に出す列の選択肢（並びの順）。表（simple）は列の見出し、表（object の配列）は
 * 行の項目（id を除く。並びは項目の ui:order）。表でなければ空。
 */
export function summaryOptions(item: FormItem): { key: string; label: string }[] {
  if (item.type === 'table')
    return item.columns
      .map((c, n) => ({ key: item.columnKeys[n] ?? '', label: c.trim() || T.columnLabel(n + 1) }))
      .filter((o) => o.key !== '');
  if (item.type !== 'json' || !item.base) return [];
  const props = asNode(asNode(item.base.node.items).properties);
  if (Object.keys(props).length === 0) return [];
  const ui = itemUiOf(item.base.ui);
  const keys = Object.keys(props).filter((k) => k !== 'id' && !k.endsWith(OTHER_SUFFIX));
  return orderKeys(keys, ui['ui:order']).map((k) => ({
    key: k,
    label: str(asNode(ui[k])['ui:title']) || str(asNode(props[k]).title) || k,
  }));
}

// ───────── セクション ─────────

/** 項目の並びの中で、セクションの順番（知らない・空の所属は最後のセクション。回答の画面と同じ） */
export function sectionRank(section: string, sections: EditorSection[]): number {
  const i = sections.findIndex((s) => s.id === section);
  return i < 0 ? sections.length - 1 : i;
}

/** 項目を、セクションの順に並べ直す（同じセクションの中の並びは保つ）。セクションがなければそのまま */
export function sortBySections(items: FormItem[], sections: EditorSection[]): FormItem[] {
  if (sections.length === 0) return items;
  return items
    .map((item, n) => ({ item, n, r: sectionRank(item.section, sections) }))
    .sort((a, b) => a.r - b.r || a.n - b.n)
    .map((x) => x.item);
}

/** 項目を、セクションの最後に置く（セクションがなければ末尾。項目の所属も決める） */
export function placeInSection(
  items: FormItem[],
  item: FormItem,
  sectionId: string,
  sections: EditorSection[],
): FormItem[] {
  if (sections.length === 0) return [...items, { ...item, section: '' }];
  const target = sections.findIndex((s) => s.id === sectionId);
  if (target < 0) return placeInSection(items, item, sections[sections.length - 1]!.id, sections);
  let at = 0;
  items.forEach((r, n) => {
    if (sectionRank(r.section, sections) <= target) at = n + 1;
  });
  return [...items.slice(0, at), { ...item, section: sectionId }, ...items.slice(at)];
}

/** 項目を別のセクションへ移す（移した先の最後に置く） */
export function moveToSection(
  items: FormItem[],
  index: number,
  sectionId: string,
  sections: EditorSection[],
): FormItem[] {
  const item = items[index];
  if (!item) return items;
  return placeInSection(
    items.filter((_, n) => n !== index),
    item,
    sectionId,
    sections,
  );
}

/** 並べ替えの一行（セクションの見出しか項目）。見出しから次の見出しまでが、そのセクションの項目 */
export type OrderRow =
  | { kind: 'section'; id: string; section: EditorSection; number: number }
  | { kind: 'item'; id: string; item: FormItem };

/** 項目を、セクションの見出しをはさんだ一列にする（並べ替えの画面） */
export function orderRows(items: FormItem[], sections: EditorSection[]): OrderRow[] {
  const row = (item: FormItem): OrderRow => ({ kind: 'item', id: `item:${item.key}`, item });
  if (sections.length === 0) return items.map(row);
  return sections.flatMap((section, n) => [
    { kind: 'section' as const, id: `section:${section.id}`, section, number: n + 1 },
    ...items.filter((i) => sectionRank(i.section, sections) === n).map(row),
  ]);
}

/** 一列に並べたものを項目に戻す。所属は直前の見出しで決め、最初の見出しより前の項目は最初のセクションに入れる */
export function itemsOfRows(rows: OrderRow[]): FormItem[] {
  let section = rows.find((r) => r.kind === 'section')?.section.id ?? '';
  const out: FormItem[] = [];
  for (const r of rows) {
    if (r.kind === 'section') section = r.section.id;
    else out.push(r.item.section === section ? r.item : { ...r.item, section });
  }
  return out;
}

/** 行を、別の行の位置へ動かす */
export function moveRow(rows: OrderRow[], id: string, overId: string): OrderRow[] {
  const from = rows.findIndex((r) => r.id === id);
  const to = rows.findIndex((r) => r.id === overId);
  if (from < 0 || to < 0 || from === to) return rows;
  const next = [...rows];
  const [moved] = next.splice(from, 1);
  next.splice(to, 0, moved!);
  return next;
}

/** 新しいセクションの id（今のものと重ならない） */
export function newSectionId(sections: EditorSection[]): string {
  let id = `sec_${randomHex().slice(0, 6)}`;
  while (sections.some((s) => s.id === id)) id = `sec_${randomHex().slice(0, 6)}`;
  return id;
}

/**
 * セクションを消す。項目は前のセクションへ（なければ次へ）移し、何も聞かない。
 * 最後の一つを消したら、項目の所属は空になる。
 */
export function deleteSection(
  items: FormItem[],
  sections: EditorSection[],
  id: string,
): { items: FormItem[]; sections: EditorSection[] } {
  const at = sections.findIndex((s) => s.id === id);
  if (at < 0) return { items, sections };
  const target = sections[at - 1]?.id ?? sections[at + 1]?.id ?? '';
  return {
    items: items.map((i) => (i.section === id ? { ...i, section: target } : i)),
    sections: sections.filter((s) => s.id !== id),
  };
}

/** セクションを上下に動かす。項目の並びもセクションの順に合わせる */
export function moveSection(
  items: FormItem[],
  sections: EditorSection[],
  id: string,
  dir: -1 | 1,
): { items: FormItem[]; sections: EditorSection[] } {
  const at = sections.findIndex((s) => s.id === id);
  const to = at + dir;
  if (at < 0 || to < 0 || to >= sections.length) return { items, sections };
  const next = [...sections];
  [next[at], next[to]] = [next[to]!, next[at]!];
  return { items: sortBySections(items, next), sections: next };
}

/** 定義の UI Schema から、セクションの一覧（編集用。項目の名前は含めない） */
export function sectionsOf(uiSchema: Ui): EditorSection[] {
  return parseSections(uiSchema).map(({ id, title, description }) => ({ id, title, description }));
}

// ───────── 定義 → 項目 ─────────

const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const strings = (v: unknown): v is string[] =>
  Array.isArray(v) && v.every((x) => typeof x === 'string');
const asList = (v: unknown): unknown[] => (Array.isArray(v) ? (v as unknown[]) : []);
const isObj = (v: unknown): v is Node => typeof v === 'object' && v !== null && !Array.isArray(v);

/**
 * 画面で作った形の表（id と c0・c1… の文の列だけ）なら、列の見出しと列の名前を返す。ほかの形は null。
 * 列の名前は番号の順（公開後に列を消しても、残る列の名前は変わらないため、飛んだ番号も読める）。
 */
function simpleColumns(node: Node): { titles: string[]; keys: string[] } | null {
  const items = asNode(node.items);
  if (items.required !== undefined || items.if !== undefined || items.allOf !== undefined)
    return null;
  const props = asNode(items.properties);
  const names = Object.keys(props).filter((k) => k !== 'id');
  if (names.some((k) => !COLUMN_KEY.test(k))) return null;
  const keys = names.sort(
    (a, b) => Number(COLUMN_KEY.exec(a)![1]) - Number(COLUMN_KEY.exec(b)![1]),
  );
  const cols = keys.map((k) => asNode(props[k]));
  if (
    cols.some((c) => Object.keys(c).sort().join() !== 'maxLength,title,type' || c.type !== 'string')
  )
    return null;
  return { titles: cols.map((c) => str(c.title)), keys };
}

/** 表の UI Schema。ui:summary だけなら、表としての画面のまま */
const plainTableUi = (ui: Ui) => Object.keys(ui).filter((k) => k !== 'ui:summary').length === 0;

function typeOf(node: Node, ui: Ui): FormItem['type'] {
  switch (kindOf(node, ui)) {
    case 'text':
      return node.pattern === undefined && node.format === undefined ? 'short' : 'json';
    case 'longtext':
      return 'long';
    case 'choice':
      return node.type === 'string' && strings(node.enum) && ui['ui:enumNames'] === undefined
        ? 'single'
        : 'json';
    case 'multi':
      return strings(asNode(node.items).enum) && ui['ui:enumNames'] === undefined
        ? 'multi'
        : 'json';
    case 'number':
      return 'number';
    case 'rating':
      return node.minimum === RATING_MIN && node.maximum === RATING_MAX ? 'rating' : 'json';
    case 'date':
      return 'date';
    case 'boolean':
      return 'boolean';
    case 'file':
      return 'file';
    case 'table':
      return simpleColumns(node) && plainTableUi(ui) ? 'table' : 'json';
    default:
      return 'json';
  }
}

/** 条件（if/then/else・allOf）の中で決まる項目の名前 */
function conditionalKeys(node: Node, out: Set<string>, depth = 0): Set<string> {
  if (depth > 16) return out;
  const subs: unknown[] = [node.then, node.else].concat(asList(node.allOf));
  for (const s of subs) {
    if (!isObj(s)) continue;
    for (const k of Object.keys(asNode(s.properties))) out.add(k);
    conditionalKeys(s, out, depth + 1);
  }
  return out;
}

/** 定義から、項目の一覧を読む（並びは ui:order。セクションがあれば所属を入れる） */
export function parseItems(schema: Node, uiSchema: Ui): FormItem[] {
  const props = asNode(schema.properties);
  const required = new Set(Array.isArray(schema.required) ? schema.required : []);
  const own = Object.keys(props);
  const isOther = (k: string) =>
    k.endsWith(OTHER_SUFFIX) &&
    asNode(uiSchema[k.slice(0, -OTHER_SUFFIX.length)])['ui:other'] === true &&
    own.includes(k.slice(0, -OTHER_SUFFIX.length));
  const extra = [...conditionalKeys(schema, new Set())].filter((k) => !own.includes(k));
  const keys = orderKeys([...own, ...extra], uiSchema['ui:order']).filter((k) => !isOther(k));
  // 所属のセクション（「その他」の自由記述は元の項目と同じ所へ）
  const sections = sectionsOf(uiSchema);
  const home = new Map<string, number>();
  parseSections(uiSchema).forEach((s, i) => s.keys.forEach((k) => !home.has(k) && home.set(k, i)));
  const sectionOf = (key: string): string => {
    if (sections.length === 0) return '';
    const base = key.endsWith(OTHER_SUFFIX) ? key.slice(0, -OTHER_SUFFIX.length) : key;
    const i = home.get(key) ?? home.get(base);
    return sections[i ?? sections.length - 1]!.id;
  };
  return keys.map((key): FormItem => {
    if (!own.includes(key))
      return { ...emptyItem(key, 'json'), title: key, conditional: true, section: sectionOf(key) };
    const node = asNode(props[key]);
    const ui = asNode(uiSchema[key]);
    const type = typeOf(node, ui);
    const other = ui['ui:other'] === true;
    const cols = type === 'table' ? simpleColumns(node)! : null;
    return {
      ...emptyItem(key, type),
      title: str(ui['ui:title']) || (typeof node.title === 'string' ? node.title : key),
      description: str(ui['ui:description']) || str(node.description),
      required: required.has(key),
      options: hasOptions(type)
        ? ((type === 'single' ? node.enum : asNode(node.items).enum) as string[]).filter(
            (o) => !(other && o === OTHER_VALUE),
          )
        : [],
      other,
      columns: cols ? cols.titles : [],
      columnKeys: cols ? cols.keys : [],
      summary: strings(ui['ui:summary']) ? [...ui['ui:summary']] : [],
      section: sectionOf(key),
      reviewerOnly: node['x-editableBy'] === 'reviewer',
      prefill: str(node['x-prefill']),
      templateFileId: str(node.templateFileId),
      base: {
        type,
        node,
        ui,
        ...(isObj(props[`${key}${OTHER_SUFFIX}`])
          ? { other: asNode(props[`${key}${OTHER_SUFFIX}`]) }
          : {}),
      },
    };
  });
}

// ───────── 項目 → 定義 ─────────

/** 種類ごとの新しい定義（見出しなどは含めない） */
function freshNode(type: ItemType): Node {
  switch (type) {
    case 'short':
      return { type: 'string', maxLength: SHORT_MAX };
    case 'long':
      return { type: 'string', maxLength: LONG_MAX };
    case 'single':
      return { type: 'string' };
    case 'multi':
      return { type: 'array', uniqueItems: true };
    case 'rating':
      return { type: 'integer', minimum: RATING_MIN, maximum: RATING_MAX };
    case 'number':
      return { type: 'number' };
    case 'date':
      return { type: 'string', format: 'date' };
    case 'boolean':
      return { type: 'boolean' };
    case 'file':
      return { type: 'string', format: 'file-ref' };
    case 'table':
      return { type: 'array' };
  }
}

/** 値があれば入れ、なければ鍵ごと消す */
function put(o: Node, k: string, v: unknown) {
  if (v === undefined || v === '' || v === false) delete o[k];
  else o[k] = v;
}

/**
 * 表の列の名前を決める。今の名前（公開した版の名前）は残し、重なる・ないものは
 * 今の名前より大きい番号の新しい名前を付ける。
 */
function tableColumns(i: FormItem, baseProps: Node): { key: string; title: string }[] {
  const used = new Set<string>();
  const taken = [...i.columnKeys, ...Object.keys(baseProps)];
  let next = taken.reduce((m, k) => {
    const n = COLUMN_KEY.exec(k);
    return n ? Math.max(m, Number(n[1])) : m;
  }, -1);
  const out: { key: string; title: string }[] = [];
  const titles = new Set<string>();
  i.columns.forEach((c, n) => {
    const title = c.trim();
    if (!title || titles.has(title)) return;
    titles.add(title);
    const own = i.columnKeys[n];
    let key = own && COLUMN_KEY.test(own) && !used.has(own) ? own : '';
    if (!key) {
      do key = `c${++next}`;
      while (used.has(key));
    }
    used.add(key);
    out.push({ key, title });
  });
  return out;
}

function writeItem(i: FormItem): { node: Node; ui: Ui; other?: Node } {
  const kept = i.base?.type === i.type ? i.base : undefined;
  const node: Node = { ...(kept ? kept.node : freshNode(i.type as ItemType)) };
  const ui: Ui = { ...(kept?.ui ?? {}) };
  const title = i.title.trim();
  // UI Schema の見出し・説明は定義より優先されるので、直したものが出るように定義へ一本化する
  if (ui['ui:title'] !== title) {
    delete ui['ui:title'];
    if (!(kept && node.title === undefined && title === i.key)) node.title = title;
  }
  if (ui['ui:description'] !== i.description.trim() || !i.description.trim()) {
    delete ui['ui:description'];
    put(node, 'description', i.description.trim());
  }
  // 要配慮の個人情報は廃止した。古い定義に残っていれば、書くときに落とす
  delete node['x-sensitive'];
  put(node, 'x-editableBy', i.reviewerOnly ? 'reviewer' : '');
  put(node, 'x-prefill', i.prefill);
  if (i.type !== 'json') put(node, 'templateFileId', i.templateFileId);
  // 「その他」も選べる値に入れる（入れないと、選んだ回答がサーバーの検査で通らない）
  const options = cleanLines(i.other ? [...i.options, OTHER_VALUE] : i.options);
  if (i.type === 'single') node.enum = options;
  if (i.type === 'multi') node.items = { ...asNode(node.items), type: 'string', enum: options };
  if (i.type === 'rating') ui['ui:widget'] = 'rating';
  // 要約に出す列（ui:summary）。書けるのは、今の表の列・項目の名前だけ
  let summaryAllowed: string[] = [];
  if (i.type === 'table') {
    // 行は、行ごとに安定した id（UUID）を持つ（11-FR-43）。列は見出しの順に、文の項目にする
    const props: Node = { id: { type: 'string', format: 'uuid' } };
    const cols = tableColumns(i, asNode(asNode(kept?.node.items).properties));
    for (const c of cols) props[c.key] = { type: 'string', title: c.title, maxLength: 200 };
    node.items = { type: 'object', properties: props };
    summaryAllowed = cols.map((c) => c.key);
  }
  if (i.type === 'json')
    summaryAllowed = Object.keys(asNode(asNode(node.items).properties)).filter((k) => k !== 'id');
  const summary = i.summary.filter((k) => summaryAllowed.includes(k));
  if (summary.length > 0) ui['ui:summary'] = summary;
  else delete ui['ui:summary'];
  if (i.type === 'json') return { node, ui, ...(kept?.other ? { other: kept.other } : {}) };
  put(ui, 'ui:other', hasOptions(i.type) && i.other);
  if (!(hasOptions(i.type) && i.other)) return { node, ui };
  return {
    node,
    ui,
    other: {
      ...(kept?.other ?? { type: 'string', maxLength: OTHER_MAX }),
      title: `${title}${OTHER_LABEL_SUFFIX}`,
    },
  };
}

/**
 * 項目の一覧から定義を作る。base は読んだときの定義で、項目のほか（条件・$defs など）はそのまま残す。
 * sections があれば ui:sections を書く（項目はセクションの順に並べ、ui:order もその並びに合わせる）。
 */
export function buildForm(
  items: FormItem[],
  base: { schema: Node; uiSchema: Ui } = { schema: {}, uiSchema: {} },
  sections: EditorSection[] = [],
): { schema: Node; uiSchema: Ui } {
  const before = new Set(Object.keys(asNode(base.schema.properties)));
  const properties: Node = {};
  const uiSchema: Ui = {};
  for (const [k, v] of Object.entries(base.uiSchema))
    if (!before.has(k) && k !== 'ui:sections') uiSchema[k] = v;
  const ordered = sortBySections(items, sections);
  const required: unknown[] = [];
  const order: string[] = [];
  for (const i of ordered) {
    order.push(i.key);
    if (i.conditional) continue;
    const w = writeItem(i);
    properties[i.key] = w.node;
    if (Object.keys(w.ui).length > 0) uiSchema[i.key] = w.ui;
    if (i.required) required.push(i.key);
    if (w.other) {
      const k = `${i.key}${OTHER_SUFFIX}`;
      properties[k] = w.other;
      order.push(k);
      const kui = asNode(base.uiSchema[k]);
      if (Object.keys(kui).length > 0) uiSchema[k] = kui;
    }
  }
  // 条件の中の項目など、一覧にない必須はそのまま残す
  if (Array.isArray(base.schema.required))
    for (const r of base.schema.required) if (!before.has(String(r))) required.push(r);
  uiSchema['ui:order'] = order;
  if (sections.length > 0)
    uiSchema['ui:sections'] = sections.map((s, idx) => ({
      id: s.id,
      title: s.title.trim(),
      description: s.description.trim(),
      keys: ordered.filter((i) => sectionRank(i.section, sections) === idx).map((i) => i.key),
    }));
  const schema: Node = {
    $schema: 'https://json-schema.org/draft/2020-12/schema',
    ...base.schema,
    type: 'object',
    properties,
  };
  if (required.length > 0) schema.required = required;
  else delete schema.required;
  return { schema, uiSchema };
}
