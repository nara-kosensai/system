/**
 * 様式（JSON Schema 2020-12 の object と UI Schema）の解釈。純粋な関数だけで、画面の部品は持たない。
 * - 項目の並び・見出し・入力の種類（ui:order・ui:widget・ui:title・ui:other など）
 * - 値から効いている項目と必須（if/then/else・allOf）
 * - 送る値（隠れた項目・審査者の項目・添付の id を除く）
 * 知らない形は kind: 'unknown' にし、画面では生の値を読み取り専用で出す。schema の文字列は HTML として扱わない。
 */
import { matches, type Schema } from './conditions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsSchema;

export type Path = (string | number)[];
export type Node = Record<string, unknown>;
export type Ui = Record<string, unknown>;
export type Kind =
  | 'text'
  | 'longtext'
  | 'number'
  | 'rating'
  | 'date'
  | 'datetime'
  | 'time'
  | 'boolean'
  | 'choice'
  | 'multi'
  | 'object'
  | 'table'
  | 'file'
  | 'unknown';

export type Option = { value: string; label: string };

export type FieldSpec = {
  key: string;
  path: Path;
  pointer: string;
  title: string;
  description?: string;
  help?: string;
  placeholder?: string;
  kind: Kind;
  node: Node;
  ui: Ui;
  required: boolean;
  /** 審査者だけが書ける項目（x-editableBy: reviewer）。回答者は読み取り専用で、送らない */
  reviewerOnly: boolean;
  options: Option[];
  /** 「その他」の自由記述を付ける（ui:other）。自由記述は OTHER_SUFFIX の兄弟の項目に入る */
  other: boolean;
  min: number;
  max: number;
  templateFileId?: string;
};

/** 「その他」の選択肢の値と、自由記述の項目名の印 */
export const OTHER_VALUE = T.otherOption;
export const OTHER_SUFFIX = '__other';

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);

/** 不正な形（真偽値のスキーマなど）は空の項目として扱う */
export const asNode = (v: unknown): Node => (isObj(v) ? v : {});
const uiOf = (ui: Ui, key: string): Ui => {
  const v = ui[key];
  return isObj(v) ? v : {};
};

/** 鍵の一覧を作るときの安全な書き込み（prototype を汚さない） */
const UNSAFE = new Set(['__proto__', 'constructor', 'prototype']);

export function otherKeyOf(key: string): string {
  return `${key}${OTHER_SUFFIX}`;
}

/**
 * 条件を当てはめた結果。今効いている項目（properties）と必須（required）。
 * 隠れた項目の値は送らないので、条件もその値がないものとして決める（条件が連なる様式で、サーバーの検査とそろえる）。
 */
export function effectiveOf(
  node: Node,
  value: unknown,
): { properties: Map<string, Node>; required: Set<string> } {
  let cur = value;
  let eff = applyConditions(node, cur);
  for (let i = 0; i < 16 && isObj(cur); i++) {
    const entries = Object.entries(cur);
    const shown = entries.filter(([k]) => eff.properties.has(k));
    if (shown.length === entries.length) break;
    cur = Object.fromEntries(shown);
    eff = applyConditions(node, cur);
  }
  return eff;
}

function applyConditions(
  node: Node,
  value: unknown,
): { properties: Map<string, Node>; required: Set<string> } {
  const properties = new Map<string, Node>();
  const required = new Set<string>();
  const visit = (s: unknown, depth: number) => {
    if (!isObj(s) || depth > 16) return;
    if (isObj(s.properties)) {
      for (const k of Object.keys(s.properties)) {
        if (UNSAFE.has(k) || properties.has(k)) continue; // 先に書いた（基本の）定義を優先する
        properties.set(k, asNode(s.properties[k]));
      }
    }
    if (Array.isArray(s.required)) {
      for (const r of s.required) if (typeof r === 'string') required.add(r);
    }
    if (Array.isArray(s.allOf)) for (const sub of s.allOf) visit(sub, depth + 1);
    if (s.if !== undefined) {
      const branch = matches(s.if as Schema, value) ? s.then : s.else;
      visit(branch, depth + 1);
    }
  };
  visit(node, 0);
  return { properties, required };
}

/** UI の ui:order の順に並べる。"*" は残りの鍵を置く位置。ui:order にない鍵は後ろに元の順で付く */
export function orderKeys(keys: string[], order: unknown): string[] {
  if (!Array.isArray(order)) return keys;
  const listed = order.filter((k): k is string => typeof k === 'string');
  const out: string[] = [];
  const seen = new Set<string>();
  const rest = keys.filter((k) => !listed.includes(k));
  for (const k of listed) {
    if (k === '*') {
      for (const r of rest) {
        if (!seen.has(r)) {
          seen.add(r);
          out.push(r);
        }
      }
    } else if (keys.includes(k) && !seen.has(k)) {
      seen.add(k);
      out.push(k);
    }
  }
  for (const k of keys) {
    if (!seen.has(k)) {
      seen.add(k);
      out.push(k);
    }
  }
  return out;
}

const RATING_MAX_SPAN = 10;

export function kindOf(node: Node, ui: Ui): Kind {
  if (node.format === 'file-ref') return 'file';
  const type = node.type;
  const widget = ui['ui:widget'];
  if (type === 'array') {
    const items = asNode(node.items);
    if (items.type === 'object' || isObj(items.properties)) return 'table';
    if (Array.isArray(items.enum) || Array.isArray(items.oneOf)) return 'multi';
    return 'unknown';
  }
  if (type === 'object' || isObj(node.properties)) return 'object';
  if (Array.isArray(node.enum) || Array.isArray(node.oneOf)) {
    if (type === undefined || type === 'string' || type === 'number' || type === 'integer')
      return 'choice';
    return 'unknown';
  }
  if (type === 'boolean') return 'boolean';
  if (type === 'number' || type === 'integer') {
    if (
      widget === 'rating' &&
      typeof node.minimum === 'number' &&
      typeof node.maximum === 'number' &&
      node.maximum - node.minimum <= RATING_MAX_SPAN
    )
      return 'rating';
    return 'number';
  }
  if (type === 'string') {
    if (node.format === 'date') return 'date';
    if (node.format === 'date-time') return 'datetime';
    if (node.format === 'time') return 'time';
    if (widget === 'textarea' || (typeof node.maxLength === 'number' && node.maxLength > 100))
      return 'longtext';
    return 'text';
  }
  return 'unknown';
}

/** 選択肢（enum・oneOf の const と title・ui:enumNames）。ui:other があれば「その他」を末尾に足す */
export function optionsOf(node: Node, ui: Ui): Option[] {
  const names = Array.isArray(ui['ui:enumNames']) ? ui['ui:enumNames'] : [];
  let opts: Option[] = [];
  if (Array.isArray(node.oneOf)) {
    opts = node.oneOf
      .map((o) => asNode(o))
      .filter((o) => o.const !== undefined)
      .map((o) => ({
        value: String(o.const),
        label: typeof o.title === 'string' ? o.title : String(o.const),
      }));
  } else if (Array.isArray(node.enum)) {
    opts = node.enum.map((v, i) => ({
      value: String(v),
      label: typeof names[i] === 'string' ? names[i] : String(v),
    }));
  } else if (isObj(node.items)) {
    return optionsOf(asNode(node.items), ui);
  }
  if (ui['ui:other'] === true && !opts.some((o) => o.value === OTHER_VALUE))
    opts.push({ value: OTHER_VALUE, label: OTHER_VALUE });
  return opts;
}

/** 項目の並び（値から効いているもの）。object の中の項目も同じ */
export function fieldsOf(node: Node, ui: Ui, value: unknown, base: Path = []): FieldSpec[] {
  const eff = effectiveOf(node, value);
  // 行の id は画面に出さない（印刷と同じ。行は追加のときに作り、送る値には残る）
  const isRow = base.length > 0 && typeof base[base.length - 1] === 'number';
  // 「その他」の自由記述は、親の項目の中に出す（FormFields の OtherText）
  const inParent = (k: string) =>
    k.endsWith(OTHER_SUFFIX) &&
    uiOf(ui, k.slice(0, -OTHER_SUFFIX.length))['ui:other'] === true &&
    eff.properties.has(k.slice(0, -OTHER_SUFFIX.length));
  const keys = orderKeys([...eff.properties.keys()], ui['ui:order']).filter(
    (k) => !(isRow && k === 'id') && !inParent(k),
  );
  return keys.map((key): FieldSpec => {
    const pn = eff.properties.get(key) ?? {};
    const kui = uiOf(ui, key);
    const kind = kindOf(pn, kui);
    const path = [...base, key];
    const str = (v: unknown) => (typeof v === 'string' ? v : undefined);
    return {
      key,
      path,
      pointer: pointerOf(path),
      title: str(kui['ui:title']) ?? str(pn.title) ?? key,
      description: str(kui['ui:description']) ?? str(pn.description),
      help: str(kui['ui:help']),
      placeholder: str(kui['ui:placeholder']),
      kind,
      node: pn,
      ui: kui,
      required: eff.required.has(key),
      reviewerOnly: pn['x-editableBy'] === 'reviewer',
      options: kind === 'choice' || kind === 'multi' ? optionsOf(pn, kui) : [],
      other: kui['ui:other'] === true,
      min: typeof pn.minimum === 'number' ? pn.minimum : 1,
      max: typeof pn.maximum === 'number' ? pn.maximum : 5,
      templateFileId: str(pn.templateFileId) ?? str(kui['ui:templateFileId']),
    };
  });
}

/** JSON Pointer（RFC 6901）。根は空文字 */
export function pointerOf(path: Path): string {
  return path.map((seg) => '/' + String(seg).replace(/~/g, '~0').replace(/\//g, '~1')).join('');
}

/** 行を表す項目の既定の列（配列の項目の UI。ui.items） */
export function itemUiOf(ui: Ui): Ui {
  return uiOf(ui, 'items');
}

/**
 * 表の行の要約に出す列（並びの順）。ui:summary に有効な列の名前があればそれ、なければ行の並びの先頭3列（id を除く）。
 * node は表（配列）の様式、ui は表の UI Schema。回答の画面と作成の画面の両方で使う。
 */
export function summaryKeysOf(node: Node, ui: Ui): string[] {
  const props = asNode(asNode(asNode(node).items).properties);
  const valid = Object.keys(props).filter((k) => k !== 'id' && !k.endsWith(OTHER_SUFFIX));
  const listed = Array.isArray(ui['ui:summary']) ? ui['ui:summary'] : [];
  const picked = [...new Set(listed.filter((k): k is string => valid.includes(k as string)))];
  if (picked.length > 0) return picked;
  return orderKeys(valid, itemUiOf(ui)['ui:order']).slice(0, 3);
}

// ───────── 値の読み書き（不変。undefined は項目を消す） ─────────

export function getIn(root: unknown, path: Path): unknown {
  let cur: unknown = root;
  for (const seg of path) {
    if (Array.isArray(cur) && typeof seg === 'number') cur = cur[seg];
    else if (isObj(cur) && typeof seg === 'string' && Object.hasOwn(cur, seg)) cur = cur[seg];
    else return undefined;
  }
  return cur;
}

const put = (obj: Record<string, unknown>, k: string, v: unknown): Record<string, unknown> => {
  if (UNSAFE.has(k)) return obj;
  if (v === undefined) delete obj[k];
  else
    Object.defineProperty(obj, k, {
      value: v,
      enumerable: true,
      writable: true,
      configurable: true,
    });
  return obj;
};

export function setIn(root: unknown, path: Path, value: unknown): unknown {
  if (path.length === 0) return value;
  const [head, ...rest] = path;
  if (typeof head === 'number') {
    const arr: unknown[] = Array.isArray(root) ? [...(root as unknown[])] : [];
    arr[head] = setIn(arr[head], rest, value);
    return arr;
  }
  if (head === undefined || UNSAFE.has(head)) return root;
  const obj = isObj(root) ? { ...root } : {};
  if (rest.length === 0) return put(obj, head, value);
  return put(obj, head, setIn(obj[head], rest, value));
}

/** 配列の項目を1つ消す */
export function removeIndex(root: unknown, arrPath: Path, index: number): unknown {
  const arr = getIn(root, arrPath);
  if (!Array.isArray(arr)) return root;
  return setIn(
    root,
    arrPath,
    arr.filter((_, i) => i !== index),
  );
}

/** 新しい行の id（仕様 43: 行の安定した id）。crypto.randomUUID は安全でない接続では無いので乱数から作る */
export function newId(): string {
  const b = new Uint8Array(16);
  globalThis.crypto.getRandomValues(b);
  b[6] = (b[6]! & 0x0f) | 0x40;
  b[8] = (b[8]! & 0x3f) | 0x80;
  const h = [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** 新しい行（項目に id があれば新しい id を入れる） */
export function newRowOf(itemNode: Node): Record<string, unknown> {
  const row: Record<string, unknown> = {};
  if (isObj(itemNode.properties) && Object.hasOwn(itemNode.properties, 'id')) row.id = newId();
  return row;
}

/** 行を足す */
export function addRow(root: unknown, arrPath: Path, itemNode: Node): unknown {
  const arr = getIn(root, arrPath);
  const list: unknown[] = Array.isArray(arr) ? arr : [];
  return setIn(root, arrPath, [...list, newRowOf(itemNode)]);
}

/** 選択肢の生の値（enum・oneOf の const・配列の項目の enum）。画面の文字列を型に戻すのに使う */
export function rawOptionsOf(node: Node): unknown[] {
  if (Array.isArray(node.enum)) return node.enum;
  if (Array.isArray(node.oneOf))
    return node.oneOf.map((o) => asNode(o).const).filter((v) => v !== undefined);
  if (isObj(node.items)) return rawOptionsOf(asNode(node.items));
  return [];
}

/** 「その他」が選ばれているか（単一・複数の両方） */
export function hasOther(v: unknown): boolean {
  return v === OTHER_VALUE || (Array.isArray(v) && v.includes(OTHER_VALUE));
}

// ───────── 送る値 ─────────

/**
 * 送る値。今効いていない項目・審査者の項目・様式にない鍵は送らない。
 */
export function pruneForSend(node: unknown, value: unknown): unknown {
  const n = asNode(node);
  if (Array.isArray(value)) return value.map((v) => pruneForSend(n.items, v));
  if (!isObj(value) || !(isObj(n.properties) || Array.isArray(n.allOf) || n.if !== undefined))
    return value;
  const eff = effectiveOf(n, value);
  const out: Record<string, unknown> = {};
  for (const k of Object.keys(value)) {
    if (UNSAFE.has(k)) continue;
    if (k.endsWith(OTHER_SUFFIX)) {
      const base = k.slice(0, -OTHER_SUFFIX.length);
      if (eff.properties.has(base) && hasOther(value[base])) out[k] = value[k];
      continue;
    }
    const pn = eff.properties.get(k);
    if (!pn || pn['x-editableBy'] === 'reviewer') continue;
    const v = value[k];
    if (v === null) continue;
    out[k] = pruneForSend(pn, v);
  }
  return out;
}

/** 値の中の添付（format: file-ref）の id を集める */
export function fileIdsOf(node: unknown, value: unknown, out: Set<string> = new Set()): string[] {
  const n = asNode(node);
  if (n.format === 'file-ref') {
    if (typeof value === 'string') out.add(value);
    return [...out];
  }
  if (Array.isArray(value)) value.forEach((v) => fileIdsOf(n.items, v, out));
  else if (isObj(value)) {
    const eff = effectiveOf(n, value);
    for (const k of Object.keys(value)) {
      const pn = eff.properties.get(k);
      if (pn) fileIdsOf(pn, value[k], out);
    }
  }
  return [...out];
}

/** 差分の pointer を、見出し（title）の列にする。見つからない所は鍵のまま */
export function titleOfPointer(node: Node, pointer: string): string {
  if (pointer === '') return '';
  const segs = pointer
    .split('/')
    .slice(1)
    .map((s) => s.replace(/~1/g, '/').replace(/~0/g, '~'));
  const titles: string[] = [];
  let cur: Node = node;
  for (const seg of segs) {
    if (Array.isArray(cur.items) || isObj(cur.items)) {
      if (/^\d+$/.test(seg)) {
        cur = asNode(cur.items);
        continue;
      }
    }
    const next =
      isObj(cur.properties) && Object.hasOwn(cur.properties, seg)
        ? asNode(cur.properties[seg])
        : undefined;
    if (!next) return segs.join(' / ');
    if (typeof next.title === 'string') titles.push(next.title);
    else titles.push(seg);
    cur = next;
  }
  return titles.join(' / ');
}
