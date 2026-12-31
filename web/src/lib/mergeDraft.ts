/**
 * 下書きの三方向のマージ（版が違ったとき、自動で取り込むかを決める）。純粋な関数だけ。
 * base は最後にサーバーと揃えた内容、mine は手元の内容、server は今のサーバーの内容。
 * 単位は最上位の鍵。`<key>` と `<key>__other`（その他の自由記述）は一つの単位として扱う。
 * - 手元とサーバーが同じ → そのまま
 * - 手元が base と同じ（手元は変えていない）→ サーバーの内容
 * - サーバーが base と同じ（相手は変えていない）→ 手元の内容
 * - 両方が違う変え方をした → 表（行に id がある配列）なら行ごとに取り込む。それでも食い違えば衝突
 *   （結果に入れず、衝突の一覧に出す）
 */

const OTHER = '__other';

/** 鍵の単位（`<key>__other` は `<key>` と同じ単位） */
export const unitOf = (key: string): string =>
  key.endsWith(OTHER) ? key.slice(0, -OTHER.length) : key;

/** 値が同じか（オブジェクトの鍵の順は問わない） */
export function sameValue(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  if (Array.isArray(a)) {
    const bb = b as unknown[];
    return a.length === bb.length && a.every((v, i) => sameValue(v, bb[i]));
  }
  const ka = Object.keys(a).filter((k) => (a as Record<string, unknown>)[k] !== undefined);
  const kb = Object.keys(b).filter((k) => (b as Record<string, unknown>)[k] !== undefined);
  if (ka.length !== kb.length) return false;
  return ka.every((k) =>
    sameValue((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]),
  );
}

type Row = Record<string, unknown> & { id: string };

/** 行の id がそろった表か（値がなければ空の表として扱う）。違う形・id の重複は null */
function rowsOf(v: unknown): Row[] | null {
  if (v === undefined) return [];
  if (!Array.isArray(v)) return null;
  const ids = new Set<string>();
  for (const r of v as unknown[]) {
    if (typeof r !== 'object' || r === null) return null;
    const id = (r as Record<string, unknown>).id;
    if (typeof id !== 'string' || ids.has(id)) return null;
    ids.add(id);
  }
  return v as Row[];
}

/**
 * 表を行ごとに取り込む。別々の行の追加・変更・削除と、同じ行の別々の列の変更は両方を残す。
 * 同じ列を違う値にした、片方が消した行をもう片方が直した、のどちらかがあれば null（選ばせる）。
 * 並びはサーバーの順で、手元で足した行を後ろに付ける。
 */
export function mergeRows(base: unknown, mine: unknown, server: unknown): Row[] | null {
  const b = rowsOf(base);
  const m = rowsOf(mine);
  const s = rowsOf(server);
  if (!b || !m || !s || m.length + s.length === 0) return null;
  const find = (rows: Row[], id: string) => rows.find((r) => r.id === id);
  const out: Row[] = [];
  for (const id of new Set([...s, ...m].map((r) => r.id))) {
    const br = find(b, id);
    const mr = find(m, id);
    const sr = find(s, id);
    if (mr && sr) {
      const { merged, conflicts } = mergeDraft(br ?? {}, mr, sr);
      if (conflicts.length > 0) return null;
      out.push(merged as Row);
      continue;
    }
    const left = (mr ?? sr)!;
    if (!br) out.push(left);
    else if (!sameValue(left, br)) return null;
  }
  return out;
}

export type MergeResult = {
  /** 衝突のない単位の結果（消えた単位は含まない） */
  merged: Record<string, unknown>;
  /** 衝突した単位（鍵の単位名）。画面で選ばせる */
  conflicts: string[];
};

export function mergeDraft(
  base: Record<string, unknown>,
  mine: Record<string, unknown>,
  server: Record<string, unknown>,
): MergeResult {
  const units = new Set(
    [...Object.keys(base), ...Object.keys(mine), ...Object.keys(server)].map(unitOf),
  );
  const merged: Record<string, unknown> = {};
  const conflicts: string[] = [];
  for (const u of units) {
    const members = [u, `${u}${OTHER}`];
    const pick = (src: Record<string, unknown>) => members.map((k) => src[k]);
    const b = pick(base);
    const m = pick(mine);
    const s = pick(server);
    const same = (x: unknown[], y: unknown[]) => x.every((v, i) => sameValue(v, y[i]));
    let take: unknown[] | null;
    if (same(m, s)) take = m;
    else if (same(m, b)) take = s;
    else if (same(s, b)) take = m;
    else take = null;
    if (take === null && b[1] === undefined && m[1] === undefined && s[1] === undefined) {
      const rows = mergeRows(b[0], m[0], s[0]);
      if (rows) take = [rows, undefined];
    }
    if (take === null) {
      conflicts.push(u);
      continue;
    }
    members.forEach((k, i) => {
      if (take[i] !== undefined) merged[k] = take[i];
    });
  }
  return { merged, conflicts };
}
