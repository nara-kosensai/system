/**
 * フォームの回答の集計（SPEC-11 §4-8。11-FR-76〜79）。集計の表示の材料を作る純粋な関数と通信。
 */
import { v1 } from '@/lib/auth';
import type { TargetKind } from '@/lib/documentsAdmin';
import { asNode, OTHER_SUFFIX } from '@/lib/forms/schema';
import { RATING_MAX, RATING_MIN } from '@/lib/forms/items';
import { TEXTS } from './texts';

const T = TEXTS.formResults;

const enc = encodeURIComponent;

// ───────── 集計（11-FR-76） ─────────

/** 集計の絞り込み（参加の種類・回答の有無） */
export type ResultFilter = {
  kind: TargetKind | '';
  /** all は問わない、yes は回答済み（承認済み）、no は未回答 */
  answered: 'all' | 'yes' | 'no';
  /** 所管部門で絞る（参加の所管部門。空は問わない。11-FR-76） */
  ownerDepartmentId: string;
};

export function resultQuery(f: ResultFilter): string {
  const p = new URLSearchParams();
  if (f.kind) p.set('participation_kind', f.kind);
  if (f.answered === 'yes') p.set('answered', 'true');
  if (f.answered === 'no') p.set('answered', 'false');
  if (f.ownerDepartmentId) p.set('ownerDepartmentId', f.ownerDepartmentId);
  const s = p.toString();
  return s ? `?${s}` : '';
}

/** URL の検索部分から絞り込みを読む（不正な値は問わないにする） */
export function resultFilterOf(search: string): ResultFilter {
  const p = new URLSearchParams(search);
  const kind = p.get('participation_kind');
  const answered = p.get('answered');
  const dept = p.get('ownerDepartmentId') ?? '';
  return {
    kind: ['exhibit', 'shop', 'stage'].includes(kind ?? '') ? (kind as TargetKind) : '',
    answered: answered === 'true' ? 'yes' : answered === 'false' ? 'no' : 'all',
    ownerDepartmentId: /^[0-9a-f-]{36}$/i.test(dept) ? dept : '',
  };
}

/** GET /requirements/{id}/survey-aggregate の一つの項目（Tally） */
export type Tally = {
  field: string;
  counts?: Record<string, number>;
  sum?: number;
  numbers?: number;
  answers: number;
  texts?: string[];
};

/** 集計の表示の一つの項目 */
export type ResultField = {
  key: string;
  title: string;
  /** この項目に答えた人数 */
  answers: number;
  kind: 'choice' | 'rating' | 'number' | 'text' | 'file';
  /** 選択・段階評価の棒（選択肢の順。答えのない選択肢も 0 件で出す） */
  bars: { label: string; count: number; percent: number }[];
  sum?: number;
  average?: number;
  texts: string[];
};

const percentOf = (count: number, base: number): number =>
  base === 0 ? 0 : Math.round((count * 1000) / base) / 10;

/**
 * 様式の定義の順に、集計の表示の材料を作る。
 * 選択肢は様式の定義の順（回答のない選択肢も 0 件）、段階評価は 1〜5 の順、自由記述は一覧。
 */
export function resultFields(schema: Record<string, unknown>, tallies: Tally[]): ResultField[] {
  const root = asNode(schema);
  const props = asNode(root.properties);
  const byField = new Map(tallies.map((t) => [t.field, t]));
  const out: ResultField[] = [];
  for (const key of Object.keys(props)) {
    // 「その他」の自由記述は親の直後に出す（下の周）
    if (key.endsWith(OTHER_SUFFIX)) continue;
    const pn = asNode(props[key]);
    const t = byField.get(key);
    const title = typeof pn.title === 'string' && pn.title ? pn.title : key;
    const answers = t?.answers ?? 0;
    const base = { key, title, answers, texts: t?.texts ?? [] };
    if (pn.format === 'file-ref') {
      out.push({ ...base, kind: 'file', bars: [] });
      continue;
    }
    const items = asNode(pn.items);
    const choices = Array.isArray(pn.enum)
      ? (pn.enum as unknown[]).map(String)
      : Array.isArray(items.enum)
        ? (items.enum as unknown[]).map(String)
        : null;
    if (choices) {
      out.push({
        ...base,
        kind: 'choice',
        bars: barsOf(choices, t?.counts ?? {}, answers),
      });
      continue;
    }
    if (pn.type === 'boolean') {
      const counts = t?.counts ?? {};
      const bars = barsOf(
        [T.yesBar, T.noBar],
        { はい: counts.true ?? 0, いいえ: counts.false ?? 0 },
        answers,
      );
      out.push({ ...base, kind: 'choice', bars });
      continue;
    }
    if (pn.type === 'integer' || pn.type === 'number') {
      const isRating =
        pn.type === 'integer' && pn.minimum === RATING_MIN && pn.maximum === RATING_MAX;
      if (isRating) {
        const scale = Array.from({ length: RATING_MAX - RATING_MIN + 1 }, (_, i) =>
          String(RATING_MIN + i),
        );
        out.push({ ...base, kind: 'rating', bars: barsOf(scale, t?.counts ?? {}, answers) });
        continue;
      }
      const numbers = t?.numbers ?? 0;
      out.push({
        ...base,
        kind: 'number',
        bars: [],
        sum: t?.sum ?? 0,
        average: numbers > 0 ? (t?.sum ?? 0) / numbers : undefined,
      });
      continue;
    }
    out.push({ ...base, kind: 'text', bars: [] });
  }
  // 「その他」の自由記述（key__other）は、親の項目の直後に別の項目として出す
  for (const key of Object.keys(props)) {
    if (!key.endsWith(OTHER_SUFFIX)) continue;
    const pn = asNode(props[key]);
    const t = byField.get(key);
    const title = typeof pn.title === 'string' && pn.title ? pn.title : key;
    const parent = key.slice(0, -OTHER_SUFFIX.length);
    const idx = out.findIndex((f) => f.key === parent);
    const field: ResultField = {
      key,
      title,
      answers: t?.answers ?? 0,
      kind: 'text',
      bars: [],
      texts: t?.texts ?? [],
    };
    out.splice(idx >= 0 ? idx + 1 : out.length, 0, field);
  }
  return out;
}

function barsOf(
  choices: string[],
  counts: Record<string, number>,
  answers: number,
): ResultField['bars'] {
  const bars = choices.map((label) => {
    const count = counts[label] ?? 0;
    return { label, count, percent: percentOf(count, answers) };
  });
  // 様式にない回答（「その他」の値など）は後ろに件数の多い順で足す
  for (const [label, count] of Object.entries(counts)) {
    if (choices.includes(label)) continue;
    bars.push({ label, count, percent: percentOf(count, answers) });
  }
  return bars;
}

/** 件数の見出し（「12件（40.0%）」）。割合は答えた人数に対して */
export const countLabel = (count: number, percent: number): string =>
  T.countWithPercent(count, percent.toFixed(1));

// ───────── 通信 ─────────

export const resultApi = {
  /** 集計（絞り込みつき。回答者は出さない） */
  aggregate: (requirementId: string, f: ResultFilter) =>
    v1<Tally[]>(`/requirements/${enc(requirementId)}/survey-aggregate${resultQuery(f)}`),
  /** 回答の CSV（管理者と所管部門のスタッフ。ダウンロードのリンク） */
  csvHref: (requirementId: string, f: ResultFilter): string =>
    `/api/v1/requirements/${enc(requirementId)}/survey-responses.csv${resultQuery(f)}`,
  /** 回答の XLSX（CSV と同じ中身と権限。ダウンロードのリンク） */
  xlsxHref: (requirementId: string, f: ResultFilter): string =>
    `/api/v1/requirements/${enc(requirementId)}/survey-responses.xlsx${resultQuery(f)}`,
};
