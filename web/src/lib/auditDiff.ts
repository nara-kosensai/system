import { TEXTS } from './texts';

const T = TEXTS.auditDiff;
// 操作履歴の before/after を、項目名つきの「何がどう変わったか」に変換する
const LABEL: Record<string, string> = {
  email: T.labelIdEmail,
  name: TEXTS.common.name,
  isAdmin: T.labelIdIsAdmin,
  targetMinutes: T.labelIdTargetMinutes,
  maxMinutes: T.labelIdMaxMinutes,
  roles: T.labelIdRoles,
  departmentId: T.labelIdDepartmentId,
  postId: T.labelIdPostId,
  restricted: T.labelIdRestricted,
  memberIds: T.labelIdMemberIds,
  startsAt: TEXTS.common.start,
  endsAt: T.labelIdEndsAt,
  minPeople: T.labelIdMinPeople,
  maxPeople: T.labelIdMaxPeople,
  opensAt: T.labelIdOpensAt,
  closesAt: T.labelIdClosesAt,
  count: T.labelIdCount,
  activatedAt: T.labelIdActivatedAt,
  ids: T.labelIdIds,
  target: T.labelIdTarget,
  created: T.labelIdCreated,
  updated: TEXTS.common.update,
  assigned: T.labelIdAssigned,
  shortageSlots: T.labelIdShortageSlots,
  shortagePeople: T.labelIdShortagePeople,
  solverStatus: T.labelIdSolverStatus,
  userId: T.labelIdUserId,
  slotId: T.labelIdSlotId,
  locked: T.labelIdLocked,
  source: T.labelIdSource,
  status: TEXTS.common.status,
  id: 'ID',
};

export type DiffRow = { key: string; label: string; before: string | null; after: string | null };

const show = (v: unknown): string => {
  if (v === null || v === undefined) return T.none;
  if (typeof v === 'boolean') return v ? T.yes : T.no;
  if (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}T/.test(v)) {
    const d = new Date(v);
    if (!Number.isNaN(d.getTime()))
      return d.toLocaleString('ja-JP', { dateStyle: 'short', timeStyle: 'short' });
  }
  if (typeof v === 'number' || typeof v === 'string') return String(v);
  return JSON.stringify(v);
};
const obj = (v: unknown): Record<string, unknown> =>
  v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};

/** 変わった項目だけを返す。作成・削除のときは全項目 */
export function diffRows(before: unknown, after: unknown): DiffRow[] {
  const b = obj(before);
  const a = obj(after);
  const keys = [...new Set([...Object.keys(b), ...Object.keys(a)])];
  return keys
    .filter((k) => JSON.stringify(b[k]) !== JSON.stringify(a[k]))
    .map((k) => ({
      key: k,
      label: LABEL[k] ?? k,
      before: k in b ? show(b[k]) : null,
      after: k in a ? show(a[k]) : null,
    }));
}

export type SummaryRow = { key: string; label: string; value: string };

/**
 * Go の操作履歴の changes を、1行ずつの要約にする。
 * before / after があれば変わった項目だけ「前 → 後」で出し、なければ入っている項目をそのまま出す。
 */
export function summaryRows(changes: unknown): SummaryRow[] {
  const c = obj(changes);
  if ('before' in c || 'after' in c) {
    return diffRows(c.before, c.after).map((r) => ({
      key: r.key,
      label: r.label,
      value: `${r.before ?? T.none} → ${r.after ?? T.none}`,
    }));
  }
  return Object.entries(c).map(([k, v]) => ({ key: k, label: LABEL[k] ?? k, value: show(v) }));
}
