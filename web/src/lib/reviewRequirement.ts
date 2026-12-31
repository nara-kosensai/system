/**
 * 要件ごとの提出の表（SPEC-13 §6・13-FR-10〜14）の読み込みと純粋な計算。
 * 列（data の最上位の項目）は URL の ?cols= で選ぶ。一括承認は選んだ審査できる行だけ。
 */
import { fetchMe } from '@/api';
import { v1 } from '@/lib/auth';
import { dueExtensionApi, type DueExtensions } from '@/lib/dueExtensions';
import {
  fetchRequirementSubmissionsTable,
  fetchSubmissionMatrix,
  type BulkApproveResult,
  type MatrixRequirement,
  type RequirementSubmissionRow,
} from '@/lib/reviews';
import { orderKeys } from '@/lib/forms/schema';
import type { SubmissionForm } from '@/lib/submissions';
import { TEXTS } from './texts';

const T = TEXTS.reviewRequirement;

export type RequirementTableData = {
  edition: string | null;
  requirement: MatrixRequirement | null;
  rows: RequirementSubmissionRow[];
  /** 読める行の様式（見出しの名前に使う）。読める行がなければ null */
  form: SubmissionForm | null;
  /** 列の候補（data の最上位の項目。最初に出てきた順） */
  keys: string[];
  /** 今選んでいる列（?cols= の順） */
  cols: string[];
  /** 団体ごとの締切の延長（管理者だけ。ほかの人は null） */
  due: DueExtensions | null;
};

/** data の最上位の項目の名前（最初に出てきた順） */
export function columnKeysOf(rows: Pick<RequirementSubmissionRow, 'data'>[]): string[] {
  const seen = new Set<string>();
  for (const r of rows) for (const k of Object.keys(r.data ?? {})) seen.add(k);
  return [...seen];
}

/** ?cols= から列を決める。指定がなければ全部。候補にない名前は捨てる */
export function colsOf(param: string | null, keys: string[]): string[] {
  if (param === null || param === '') return keys;
  const want = new Set(param.split(',').filter(Boolean));
  return keys.filter((k) => want.has(k));
}

/** 列の見出し。様式の title があればそれ、なければ鍵の名前 */
export function titleOfColumn(form: SubmissionForm | null, key: string): string {
  const props = (form?.schema as { properties?: Record<string, { title?: unknown }> } | undefined)
    ?.properties;
  const t = props?.[key]?.title;
  return typeof t === 'string' && t !== '' ? t : key;
}

const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;

/** 値を表に出す文字。空は「—」。配列は「、」でつなぐ */
export function cellTextOf(v: unknown): string {
  if (v === null || v === undefined || v === '') return '—';
  if (typeof v === 'boolean') return v ? T.yesText : T.noText;
  if (typeof v === 'number') return String(v);
  // 添付の項目の値はファイルの id。番号を見せても読めないので、付いていることだけ出す（中身は提出の画面で開く）
  if (typeof v === 'string') return UUID.test(v) ? T.attachmentPresent : v;
  if (Array.isArray(v)) return v.length === 0 ? '—' : v.map(cellTextOf).join('、');
  // 表の行など。行の id は出さない
  return Object.entries(v)
    .filter(([k]) => k !== 'id')
    .map(([, x]) => cellTextOf(x))
    .join(' ');
}

/** 列の合計。すべての値が数値なら合計、それ以外（空を含む）は null（合計を出さない） */
export function sumOf(rows: Pick<RequirementSubmissionRow, 'data'>[], key: string): number | null {
  let total = 0;
  let any = false;
  for (const r of rows) {
    const v = r.data?.[key];
    if (v === undefined || v === null) continue;
    if (typeof v !== 'number') return null;
    total += v;
    any = true;
  }
  return any ? total : null;
}

/** 一括承認の選べる行（審査できる行だけ） */
export const selectableIds = (
  rows: Pick<RequirementSubmissionRow, 'submissionId' | 'reviewable'>[],
) => rows.filter((r) => r.reviewable).map((r) => r.submissionId);

/** 一括承認の失敗の理由（問題の type を日本語に。知らないものは一般の文） */
export function bulkFailureText(error?: string): string {
  switch (error) {
    case 'review-not-allowed':
      return T.notOurStageFailure;
    case 'version-mismatch':
    case 'not-reviewing':
    case 'invalid-transition':
      return TEXTS.review.decidedByOther;
    case 'not-found':
      return T.submissionNotFound;
    case 'review-drafts-exist':
      return T.sharedDraftBulkBlocked;
    default:
      return T.approveFailed;
  }
}

/** 結果の表示用（失敗の行は、団体・企画の名前と理由つき） */
export function summarizeBulk(result: BulkApproveResult, rows: RequirementSubmissionRow[]) {
  const names = new Map(
    rows.map((r) => [r.submissionId, `${r.organizationName} ${r.participationName}`]),
  );
  return {
    approved: result.approved,
    failed: result.failed,
    failures: result.items
      .filter((i) => !i.ok)
      .map((i) => ({
        submissionId: i.submissionId,
        name: names.get(i.submissionId) ?? TEXTS.common.submit,
        reason: bulkFailureText(i.error),
      })),
  };
}

/** 読み込み。要件の名前は同じ年度のマトリクスから引く（edition がなければ名前は出さない） */
export async function loadRequirementTable(
  requirementId: string,
  request: Request,
): Promise<RequirementTableData> {
  const url = new URL(request.url);
  const edition = url.searchParams.get('edition');
  const [rows, matrix, due] = await Promise.all([
    fetchRequirementSubmissionsTable(requirementId),
    edition ? fetchSubmissionMatrix(edition).catch(() => null) : Promise.resolve(null),
    fetchMe().then((me) => (me?.isAdmin ? dueExtensionApi.list(requirementId) : null)),
  ]);
  const requirement = matrix?.requirements.find((r) => r.id === requirementId) ?? null;
  const readable = rows.find((r) => r.readable);
  const form = readable
    ? await v1<SubmissionForm>(
        `/submissions/${encodeURIComponent(readable.submissionId)}/form`,
      ).catch(() => null)
    : null;
  // サーバーの JSON は鍵の順を保たないので、様式の並びにそろえる
  const keys = orderKeys(columnKeysOf(rows), form?.uiSchema['ui:order']);
  return {
    edition,
    requirement,
    rows,
    form,
    keys,
    due,
    cols: colsOf(url.searchParams.get('cols'), keys),
  };
}
