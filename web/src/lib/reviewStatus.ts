/**
 * 提出の状況（マトリクス）の画面の純粋な計算と読み込み（SPEC-13 §6・13-FR-01〜07）。
 * 絞り込みはすべて URL（?edition= など）に持つ。表は見える範囲だけ描くので、行の位置の計算を関数に分けてテストする。
 */
import { fetchMe, type Me } from '@/api';
import { v1 } from '@/lib/auth';
import { type ParticipationKind } from '@/lib/orgs';
import {
  fetchFiscalYears,
  fetchReviewSummary,
  fetchSubmissionMatrix,
  submissionMatrixCsvHref,
  type FiscalYearRef,
  type MatrixCell,
  type MatrixCellStatus,
  type MatrixFilter,
  type MatrixRow,
  type SubmissionMatrix,
} from '@/lib/reviews';
import { TEXTS } from './texts';

export const CELL_STATUSES: MatrixCellStatus[] = [
  'not_started',
  'draft',
  'submitted',
  'reviewing',
  'returned',
  'approved',
  'rejected',
  'not_applicable',
];

/** 締切の近さ（日）の選び方。0 は今日まで。空なら絞らない */
export const DUE_WITHIN_OPTIONS = [7, 14, 30] as const;

/** 画面の絞り込み（URL の値そのもの）。mine は「自分が審査できるものだけ」（画面で絞る） */
export type StatusQuery = {
  edition?: string;
  kind?: ParticipationKind;
  ownerDepartmentId?: string;
  participationStatus?: string;
  cellStatus?: MatrixCellStatus;
  dueWithinDays?: number;
  mine: boolean;
  /** 上の数を押したときの絞り込み（表に出す行を、その状態のセルを持つ行だけにする） */
  summary?: SummaryKey;
};

const KINDS: ParticipationKind[] = ['exhibit', 'shop', 'stage'];

export type SummaryKey = 'late' | 'waiting' | 'fixing' | 'approved';
const SUMMARY_KEYS: readonly SummaryKey[] = ['late', 'waiting', 'fixing', 'approved'];

/** 上の数の状態に当たるセルか（summaryOf と同じ決まり） */
export const isSummaryCell = (key: SummaryKey, c: Pick<MatrixCell, 'status' | 'late'>): boolean => {
  switch (key) {
    case 'waiting':
      return c.status === 'submitted' || c.status === 'reviewing';
    case 'fixing':
      return c.status === 'returned';
    case 'approved':
      return c.status === 'approved';
    case 'late':
      return c.late && c.status !== 'approved';
  }
};

/** URL の検索（?…）から絞り込みを読む。知らない値は捨てる */
export function statusQueryOf(search: string | URLSearchParams): StatusQuery {
  const p = typeof search === 'string' ? new URLSearchParams(search) : search;
  const pick = <T extends string>(key: string, allowed: readonly T[]): T | undefined => {
    const v = p.get(key);
    return allowed.find((a) => a === v);
  };
  const due = Number(p.get('due'));
  const uuid = (v: string | null) => (v && /^[0-9a-f-]{36}$/i.test(v) ? v : undefined);
  return {
    edition: uuid(p.get('edition')),
    kind: pick('kind', KINDS),
    ownerDepartmentId: uuid(p.get('dept')),
    participationStatus: p.get('pstatus') || undefined,
    cellStatus: pick('cell', CELL_STATUSES),
    dueWithinDays: (DUE_WITHIN_OPTIONS as readonly number[]).includes(due) ? due : undefined,
    mine: p.get('mine') === '1',
    summary: pick('sum', SUMMARY_KEYS),
  };
}

/** API に送る絞り込み（mine は送らない。画面で絞る） */
export const matrixFilterOf = (q: StatusQuery): MatrixFilter => ({
  kind: q.kind,
  ownerDepartmentId: q.ownerDepartmentId,
  participationStatus: q.participationStatus,
  cellStatus: q.cellStatus,
  dueWithinDays: q.dueWithinDays,
});

/** 絞り込みの URL（変えた項目だけ上書き。空の値は消す） */
export function statusHref(q: StatusQuery, change: Partial<StatusQuery> = {}): string {
  const m = { ...q, ...change };
  const p = new URLSearchParams();
  if (m.edition) p.set('edition', m.edition);
  if (m.kind) p.set('kind', m.kind);
  if (m.ownerDepartmentId) p.set('dept', m.ownerDepartmentId);
  if (m.participationStatus) p.set('pstatus', m.participationStatus);
  if (m.cellStatus) p.set('cell', m.cellStatus);
  if (m.dueWithinDays !== undefined) p.set('due', String(m.dueWithinDays));
  if (m.mine) p.set('mine', '1');
  if (m.summary) p.set('sum', m.summary);
  const s = p.toString();
  return s ? `/review/status?${s}` : '/review/status';
}

/** 「自分が審査できるものだけ」のとき、審査できるセルを一つでも持つ行だけ残す */
export function rowsFor(rows: MatrixRow[], q: StatusQuery): MatrixRow[] {
  let out = q.mine ? rows.filter((r) => r.cells.some((c) => c.reviewable)) : rows;
  if (q.summary) {
    const key = q.summary;
    out = out.filter((r) => r.cells.some((c) => isSummaryCell(key, c)));
  }
  return out;
}

/** セルの見せ方。記号・文字・色の三つで出す（対象外は「—」） */
export type CellView = {
  symbol: string;
  label: string;
  tone: 'neutral' | 'progress' | 'pending' | 'success' | 'danger';
};

const CELL_VIEW: Record<MatrixCellStatus, CellView> = {
  not_applicable: { symbol: '—', label: TEXTS.reviewStatus.cellViewNotApplicable, tone: 'neutral' },
  not_started: { symbol: '□', label: TEXTS.reviewStatus.cellViewNotStarted, tone: 'pending' },
  draft: { symbol: '✎', label: TEXTS.reviewStatus.cellViewDraft, tone: 'pending' },
  submitted: { symbol: '◆', label: TEXTS.reviewStatus.cellViewSubmitted, tone: 'progress' },
  reviewing: { symbol: '◎', label: TEXTS.reviewStatus.cellViewReviewing, tone: 'progress' },
  returned: { symbol: '↩', label: TEXTS.reviewStatus.cellViewReturned, tone: 'danger' },
  approved: { symbol: '✓', label: TEXTS.reviewStatus.cellViewApproved, tone: 'success' },
  rejected: { symbol: '✕', label: TEXTS.common.reject, tone: 'danger' },
};

export const cellViewOf = (c: Pick<MatrixCell, 'status'>): CellView =>
  CELL_VIEW[c.status] ?? { symbol: '?', label: c.status, tone: 'neutral' };

/** 締切を過ぎていて、まだ承認されていない列の印（遅延の印は別に出す） */
export const isOverdue = (dueAt: string | null, now: number): boolean =>
  dueAt !== null && new Date(dueAt).getTime() < now;

/**
 * 仮想化の表示範囲。行の高さは固定。scrollTop と表の高さから、見える行の範囲（end は含まない）を返す。
 * 上下に overscan 行ぶん余分に描いて、スクロールの途切れを防ぐ。
 */
export function visibleRange(
  scrollTop: number,
  viewportHeight: number,
  rowHeight: number,
  count: number,
  overscan = 6,
): { start: number; end: number } {
  if (count <= 0 || rowHeight <= 0) return { start: 0, end: 0 };
  const first = Math.floor(Math.max(0, scrollTop) / rowHeight);
  const last = Math.ceil((Math.max(0, scrollTop) + Math.max(0, viewportHeight)) / rowHeight);
  return {
    start: Math.min(count, Math.max(0, first - overscan)),
    end: Math.min(count, Math.max(0, last + overscan)),
  };
}

// ───────── 読み込み（loader） ─────────

/** 所管部門の一覧（管理者向けの API。スタッフは取れないので、絞り込みを出さない） */
export type DepartmentRef = { id: string; name: string };
/** 年度の部門の一覧（管理者だけ取れる。取れないときは空。所管部門の絞り込みに使う） */
export const fetchDepartments = (fiscalYearId: string): Promise<DepartmentRef[]> =>
  v1<{ id: string; name: string; active: boolean }[]>(
    `/departments?fiscalYearId=${encodeURIComponent(fiscalYearId)}`,
  ).then((ds) => ds.filter((d) => d.active).map(({ id, name }) => ({ id, name })));

export type StatusData = {
  years: FiscalYearRef[];
  /** 表示している年度（URL → 今の年度 の順） */
  edition: string | null;
  query: StatusQuery;
  /** edition がないときは null */
  matrix: SubmissionMatrix | null;
  departments: DepartmentRef[];
  me: Me | null;
};

/** 状況の画面の読み込み。年度・絞り込みは URL から */
export async function loadStatus(request: Request): Promise<StatusData> {
  const query = statusQueryOf(new URL(request.url).searchParams);
  const [years, summary, me] = await Promise.all([
    fetchFiscalYears(),
    fetchReviewSummary().catch(() => null),
    fetchMe(),
  ]);
  const edition =
    query.edition ??
    summary?.fiscalYearId ??
    years.find((y) => y.isCurrent)?.id ??
    years[0]?.id ??
    null;
  const q = { ...query, edition: edition ?? undefined };
  if (!edition) return { years, edition, query: q, matrix: null, departments: [], me };
  const [matrix, departments] = await Promise.all([
    fetchSubmissionMatrix(edition, matrixFilterOf(q)),
    fetchDepartments(edition).catch(() => []),
  ]);
  return { years, edition, query: q, matrix, departments, me };
}

/** CSV のリンク（表示している絞り込みと同じ） */
export const statusCsvHref = (edition: string, q: StatusQuery): string =>
  submissionMatrixCsvHref(edition, matrixFilterOf(q));

/**
 * 状況の上の数（見直し案の「遅れ・審査待ち・直し待ち・承認済み」）。表に出している行の、セルの数。
 * 遅れは、遅れの印（late）があって、まだ承認されていないセル。
 */
export const summaryOf = (rows: { cells: Pick<MatrixCell, 'status' | 'late'>[] }[]) => {
  const out = { late: 0, waiting: 0, fixing: 0, approved: 0 };
  for (const row of rows) {
    for (const c of row.cells) {
      if (c.status === 'submitted' || c.status === 'reviewing') out.waiting += 1;
      else if (c.status === 'returned') out.fixing += 1;
      else if (c.status === 'approved') out.approved += 1;
      if (c.late && c.status !== 'approved') out.late += 1;
    }
  }
  return out;
};
