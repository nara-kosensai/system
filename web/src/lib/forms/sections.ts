/**
 * フォームのセクション（SPEC-11 11-FR-80）。UI Schema の ui:sections に、項目の名前の組として持つ。
 * 回答の画面は1セクションを1ページとして出す。ui:sections がなければ、全体で1ページ。純粋な関数だけ。
 */
import { OTHER_SUFFIX, fieldsOf, getIn, type FieldSpec, type Ui } from './schema';

export type FormSection = {
  id: string;
  title: string;
  description: string;
  /** このセクションの項目の名前（並びは ui:order に従う） */
  keys: string[];
};

export type FormPage = { id: string; title: string; description: string; fields: FieldSpec[] };

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);
const str = (v: unknown): string => (typeof v === 'string' ? v : '');

/** UI Schema からセクションを読む。壊れた形・重複する id は捨てる */
export function parseSections(uiSchema: Ui): FormSection[] {
  const raw = uiSchema['ui:sections'];
  if (!Array.isArray(raw)) return [];
  const ids = new Set<string>();
  const out: FormSection[] = [];
  for (const s of raw as unknown[]) {
    if (!isObj(s)) continue;
    const id = str(s.id);
    if (!id || ids.has(id)) continue;
    ids.add(id);
    const keys = Array.isArray(s.keys)
      ? (s.keys as unknown[]).filter((k): k is string => typeof k === 'string')
      : [];
    out.push({ id, title: str(s.title), description: str(s.description), keys });
  }
  return out;
}

/** 「その他」の自由記述は、元の項目と同じセクションに置く */
const ownerKey = (key: string) =>
  key.endsWith(OTHER_SUFFIX) ? key.slice(0, -OTHER_SUFFIX.length) : key;

/**
 * 今効いている項目を、ページに分ける。どのセクションにもない項目は最後のページに置く（出し忘れない）。
 * 条件で項目が一つも出ないセクションは飛ばす。
 */
export function pagesOf(uiSchema: Ui, fields: FieldSpec[]): FormPage[] {
  const sections = parseSections(uiSchema);
  if (sections.length === 0) return [{ id: '', title: '', description: '', fields }];
  const home = new Map<string, number>();
  sections.forEach((s, i) => s.keys.forEach((k) => !home.has(k) && home.set(k, i)));
  const pages: FormPage[] = sections.map(({ id, title, description }) => ({
    id,
    title,
    description,
    fields: [],
  }));
  for (const f of fields) {
    const i = home.get(f.key) ?? home.get(ownerKey(f.key)) ?? pages.length - 1;
    pages[i]!.fields.push(f);
  }
  const shown = pages.filter((p) => p.fields.length > 0);
  return shown.length > 0 ? shown : [pages[0]!];
}

/** 項目（JSON Pointer）があるページの番号。なければ -1 */
export function pageIndexOf(pages: FormPage[], pointer: string): number {
  return pages.findIndex((p) =>
    p.fields.some((f) => pointer === f.pointer || pointer.startsWith(`${f.pointer}/`)),
  );
}

/** 値が入っているか（空・null・未定義は入っていない。false は入っている） */
export function hasValue(v: unknown): boolean {
  if (v === undefined || v === null || v === '') return false;
  if (Array.isArray(v)) return v.some(hasValue);
  if (typeof v === 'object') return Object.values(v).some(hasValue);
  return true;
}

/** ページの必須の項目（見えているもの）を入れ終えたか。審査者の項目は数えない */
export function requiredDone(fields: FieldSpec[], data: Record<string, unknown>): boolean {
  return fields.every((f) => {
    if (f.reviewerOnly) return true;
    if (f.kind === 'object') {
      return requiredDone(fieldsOf(f.node, f.ui, getIn(data, f.path), f.path), data);
    }
    return !f.required || hasValue(getIn(data, f.path));
  });
}
