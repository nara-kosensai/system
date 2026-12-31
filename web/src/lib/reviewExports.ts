/**
 * 審査の「出力」（/review/exports・13-FR-20〜24）。出展者リスト・名札・店札・書類の ZIP を依頼する。
 * 依頼は待ち行列で作られる（202）。作り終えたら、依頼した人だけが 24 時間のあいだ取り出せる。
 */
import { fetchMe, type Me } from '@/api';
import { v1, v1Status } from '@/lib/auth';
import type { ParticipationKind } from '@/lib/orgs';
import {
  fetchFiscalYears,
  fetchSubmissionMatrix,
  type FiscalYearRef,
  type MatrixRequirement,
} from '@/lib/reviews';
import { TEXTS } from './texts';

const T = TEXTS.reviewExports;

/** 出力の種類（API の ExportRequest.kind と同じ値） */
export type ExportKind =
  'exhibitor-list' | 'exhibitor-list-pdf' | 'name-tags' | 'shop-signs' | 'documents-zip';

/** 出力の状態（依頼の応答と、状態を読む応答で同じ値） */
export type ExportState = 'queued' | 'running' | 'done' | 'failed';

/** 出力の状態を読んだ結果。作り終えたときだけ downloadUrl が付く */
export type ExportJob = {
  id: string;
  kind: ExportKind;
  state: ExportState;
  error?: string;
  name?: string;
  createdAt: string;
  finishedAt?: string | null;
  expiresAt: string;
  downloadUrl?: string;
};

/** 画面で持つ依頼の一覧の一行。依頼した種類の名前を付けておく */
export type ExportRequestRow = {
  id: string;
  label: string;
  state: ExportState;
  error?: string;
  name?: string;
  downloadUrl?: string;
  expiresAt?: string;
};

export type ExportsData = {
  years: FiscalYearRef[];
  edition: string | null;
  /** 書類の ZIP で選ぶ要件（今の年度） */
  requirements: MatrixRequirement[];
  me: Me | null;
};

/** 今の年度を開く。URL の edition があり、年度の一覧にあればそれを使う */
export async function loadExports(request: Request): Promise<ExportsData> {
  const requested = new URL(request.url).searchParams.get('edition');
  const [years, me] = await Promise.all([fetchFiscalYears(), fetchMe()]);
  const edition =
    (requested && years.some((y) => y.id === requested) ? requested : null) ??
    years.find((y) => y.isCurrent)?.id ??
    years[0]?.id ??
    null;
  if (!edition) return { years, edition, requirements: [], me };
  const matrix = await fetchSubmissionMatrix(edition);
  return { years, edition, requirements: matrix.requirements, me };
}

const enc = encodeURIComponent;

export const exportApi = {
  /** 出力を依頼する（202。本文に id と state が来る。v1 は 202 の本文を捨てるので v1Status を使う） */
  request: async (body: {
    kind: ExportKind;
    fiscalYearId: string;
    requirementId?: string;
    /** 参加の種類で絞る（空は絞らない） */
    participationKind?: ParticipationKind;
  }): Promise<{ id: string; state: ExportState }> => {
    const { body: accepted } = await v1Status<{ id: string; state: ExportState }>(
      '/exports',
      'POST',
      body,
    );
    if (!accepted) throw new Error(T.exportApiRequest);
    return accepted;
  },
  /** 依頼の状態を読む（依頼した人だけ） */
  get: (id: string): Promise<ExportJob> => v1<ExportJob>(`/exports/${enc(id)}`),
};

/** 取り出しのリンク。API は /api/v1 の下にあるので、相対の path なら前に付ける */
export const downloadHref = (url: string): string =>
  url.startsWith('/api/') ? url : `/api/v1${url}`;

/** 出力の種類の名前（画面の表示と、依頼の一覧の両方で使う） */
export const EXPORT_LABELS: Record<ExportKind, string> = {
  'exhibitor-list': T.exportExhibitorList,
  'exhibitor-list-pdf': T.exportExhibitorListPdf,
  'name-tags': T.exportNameTags,
  'shop-signs': T.exportShopSigns,
  'documents-zip': TEXTS.review.documentZip,
};

export const exportStateLabel = (state: ExportState): string =>
  ({
    queued: T.exportStateLabelQueued,
    running: T.exportStateLabelRunning,
    done: T.exportStateLabelDone,
    failed: T.exportStateLabelFailed,
  })[state];

/** 依頼の一覧の行を、応答の状態で更新する */
export function applyJob(row: ExportRequestRow, job: ExportJob): ExportRequestRow {
  return {
    ...row,
    state: job.state,
    error: job.error,
    name: job.name,
    downloadUrl: job.downloadUrl ? downloadHref(job.downloadUrl) : undefined,
    expiresAt: job.expiresAt,
  };
}

/** まだ作っている途中の行（状態を読み直す対象） */
export const isPending = (row: ExportRequestRow): boolean =>
  row.state === 'queued' || row.state === 'running';
