/**
 * 審査（SPEC-11・13）の型・取得・文言。KOS の API（/api/v1）の形を手で書いたもの（services/system/api/openapi.yaml の契約）。
 * 審査待ち・審査の画面（lib/reviewScreen.ts）と、状況の表・要件ごとの表（routes/review/）の両方から使う。
 */
import { useSyncExternalStore } from 'react';
import { v1 } from '@/lib/auth';
import type { TextSegment } from '@/lib/reviewDrafts';
import {
  kindLabel,
  statusLabel,
  type ParticipationKind,
  type ParticipationStatus,
} from '@/lib/orgs';
import { TEXTS } from './texts';

const T = TEXTS.reviews;

/** 提出の状態（審査の画面で使う。団体の画面の SubmissionStatus と同じ値） */
export type ReviewStatus =
  'not_started' | 'draft' | 'submitted' | 'reviewing' | 'approved' | 'returned' | 'rejected';

const REVIEW_STATUS_LABELS: Record<ReviewStatus, string> = {
  not_started: T.reviewStatusNotStarted,
  draft: T.reviewStatusDraft,
  submitted: T.reviewStatusSubmitted,
  reviewing: T.reviewStatusReviewing,
  approved: T.reviewStatusApproved,
  returned: T.reviewStatusReturned,
  rejected: TEXTS.common.reject,
};

export const reviewStatusLabel = (status: string): string =>
  (REVIEW_STATUS_LABELS as Record<string, string>)[status] ?? status;

/** 参加の種類・状態の名前は団体の画面と同じもの（lib/orgs.ts） */
export const reviewKindLabel = kindLabel;
export const participationStatusLabel = (status: string): string => statusLabel(status);

/** 判断の日本語の名前（承認・差し戻し・却下） */
export const DECISION_LABELS: Record<ReviewDecision, string> = {
  approve: TEXTS.common.approve,
  return: T.reviewStatusReturned,
  reject: TEXTS.common.reject,
};

export type ReviewDecision = 'approve' | 'return' | 'reject';

// ───────── 1. 自分の審査の概要（GET /me/review-summary・ログインだけ必要） ─────────

/** 今の年度での自分の審査の立場。reviewer = 今の段の担当、staff = スタッフか管理者。pending = 審査待ちの件数 */
export type ReviewSummary = {
  fiscalYearId?: string;
  reviewer: boolean;
  staff: boolean;
  pending: number;
};

let summary: ReviewSummary | null = null;
const listeners = new Set<() => void>();

/** 取るたびに、ナビの件数（useReviewPending）も新しくする。判断のあとは、これを呼ぶだけでよい */
export const fetchReviewSummary = async (): Promise<ReviewSummary> => {
  summary = await v1<ReviewSummary>('/me/review-summary');
  listeners.forEach((l) => l());
  return summary;
};

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

/** ナビに出す審査待ちの件数。まだ取っていなければ initial */
export const useReviewPending = (initial: number): number =>
  useSyncExternalStore(subscribe, () => summary?.pending ?? initial);

// ───────── 2. 審査待ちの一覧（GET /me/reviews） ─────────

/** 審査待ちの1件。自分が今の段の担当で、submitted か reviewing のもの */
export type ReviewItem = {
  submissionId: string;
  requirementId: string;
  requirementName: string;
  participationId: string;
  participationName: string;
  participationKind: ParticipationKind;
  organizationName: string;
  status: 'submitted' | 'reviewing';
  late: boolean;
  submittedAt: string;
  stagePosition: number;
  stageCount: number;
  /** 今の段の担当の key（ReviewerRole） */
  stageRole: string;
  stageRoleName: string;
  stageDueAt?: string;
  /** 直前の改訂から変わった項目の数（初めての提出は 0） */
  changedCount?: number;
};

/** edition を省くと今の年度 */
/** 一覧の状態（審査待ち・直し待ち・終わった） */
export type ReviewQueueState = 'waiting' | 'fixing' | 'done';

/** 状態ごとの件数（タブの数に使う） */
export type ReviewCounts = { waiting: number; fixing: number; done: number };
export const fetchMyReviewCounts = (edition?: string): Promise<ReviewCounts> => {
  const q = edition ? `?edition=${encodeURIComponent(edition)}` : '';
  return v1<ReviewCounts>(`/me/review-counts${q}`);
};

export const fetchMyReviews = (edition?: string, state?: ReviewQueueState): Promise<ReviewItem[]> => {
  const params = new URLSearchParams();
  if (edition) params.set('edition', edition);
  if (state) params.set('state', state);
  const q = params.toString() ? `?${params.toString()}` : '';
  return v1<ReviewItem[]>(`/me/reviews${q}`);
};

// ───────── 3. 審査の文脈（GET /submissions/{id}/review-context） ─────────

/** 段の決まり（審査の画面の段の一覧に出す） */
export type ReviewStage = {
  position: number;
  /** 担当の key（ReviewerRole） */
  role: string;
  roleName: string;
  /** 通過条件。one は1人の承認で通り、all は全員の承認で通る */
  passRule: 'one' | 'all';
  deadlineBusinessDays: number;
};

/** 過去の判断の1件（新しい順）。revisionNumber の版に対する判断 */
export type ReviewRecord = {
  revisionNumber: number;
  stagePosition: number;
  decision: ReviewDecision;
  reason?: string;
  /** 理由の部分ごとの書いた人（共有の下書きから来たものだけ） */
  reasonSegments?: TextSegment[];
  /** 判断した人の ID（アイコン用） */
  reviewerId?: string;
  reviewerName: string;
  reviewerData: Record<string, unknown>;
  at: string;
};

export type ReviewContext = {
  submissionId: string;
  /** 再提出で変わった項目の数（直前の改訂と今の改訂の差分の件数） */
  changedCount?: number;
  participation: {
    id: string;
    name: string;
    kind: ParticipationKind;
    status: ParticipationStatus;
    organizationName: string;
    location: string;
    customerCode?: string;
  };
  requirementId: string;
  requirementName: string;
  stages: ReviewStage[];
  currentStage: number;
  stageDueAt?: string;
  canReview: boolean;
  approvedByMe: boolean;
  /** 今書きかけの、審査者だけの項目 */
  reviewerData: Record<string, unknown>;
  submittedById?: string;
  submittedByName?: string;
  /** 承認の取り消しの依頼（二人目の承認を待っている。なければ省く。11-FR-25） */
  revokeRequest?: { requestedBy: string; reason: string; at: string };
  reviews: ReviewRecord[];
};

/** 管理者か、その要件のどれかの段の担当だけ。ほかは 404 */
export const fetchReviewContext = (submissionId: string): Promise<ReviewContext> =>
  v1<ReviewContext>(`/submissions/${encodeURIComponent(submissionId)}/review-context`);

// ───────── 5. 提出状況のマトリクス・要件の表（readable を含む） ─────────

/** セルの状態（マトリクスの絞り込みと同じ値） */
export type MatrixCellStatus =
  | 'not_applicable'
  | 'not_started'
  | 'draft'
  | 'submitted'
  | 'reviewing'
  | 'returned'
  | 'approved'
  | 'rejected';

export type MatrixRequirement = {
  id: string;
  name: string;
  dueAt: string | null;
  required: boolean;
  /** 承認済みのセルの数 */
  approved: number;
  /** 対象のセルの数（対象外を除く） */
  targets: number;
};

export type MatrixCell = {
  requirementId: string;
  /** member の要件は複数の提出をまとめるので null */
  submissionId: string | null;
  status: MatrixCellStatus;
  late: boolean;
  /** この団体だけに延ばした締切（11-FR-87） */
  extendedDueAt?: string;
  /** 自分が今の段で審査できる */
  reviewable: boolean;
  /** 見る人がその提出を Access で読めるか（submissionId が null なら false） */
  readable: boolean;
};

export type MatrixRow = {
  participationId: string;
  organizationName: string;
  participationName: string;
  kind: ParticipationKind;
  status: string;
  cells: MatrixCell[];
};

export type SubmissionMatrix = {
  requirements: MatrixRequirement[];
  rows: MatrixRow[];
};

/** マトリクスの絞り込み（URL に持つ値と同じ名前。空の項目は送らない） */
export type MatrixFilter = {
  kind?: ParticipationKind;
  ownerDepartmentId?: string;
  participationStatus?: string;
  cellStatus?: MatrixCellStatus;
  dueWithinDays?: number;
};

const matrixQuery = (f: MatrixFilter): string => {
  const p = new URLSearchParams();
  if (f.kind) p.set('kind', f.kind);
  if (f.ownerDepartmentId) p.set('ownerDepartmentId', f.ownerDepartmentId);
  if (f.participationStatus) p.set('participationStatus', f.participationStatus);
  if (f.cellStatus) p.set('cellStatus', f.cellStatus);
  if (f.dueWithinDays !== undefined) p.set('dueWithinDays', String(f.dueWithinDays));
  const s = p.toString();
  return s ? `?${s}` : '';
};

export const fetchSubmissionMatrix = (
  fiscalYearId: string,
  filter: MatrixFilter = {},
): Promise<SubmissionMatrix> =>
  v1<SubmissionMatrix>(
    `/fiscal-years/${encodeURIComponent(fiscalYearId)}/submission-matrix${matrixQuery(filter)}`,
  );

/** CSV の URL（同じ絞り込み。ダウンロードのリンクに使う） */
export const submissionMatrixCsvHref = (fiscalYearId: string, filter: MatrixFilter = {}): string =>
  `/api/v1/fiscal-years/${encodeURIComponent(fiscalYearId)}/submission-matrix.csv${matrixQuery(filter)}`;

/** 要件の提出の中身を表で読む行（各提出の最新の改訂。列の選び方は画面が決める） */
export type RequirementSubmissionRow = {
  submissionId: string;
  participationId: string;
  organizationName: string;
  participationName: string;
  respondentId?: string | null;
  status: ReviewStatus;
  late: boolean;
  /** この団体だけに延ばした締切（11-FR-87） */
  extendedDueAt?: string;
  /** 最新の改訂の番号。改訂がなければ null */
  revisionNumber: number | null;
  /** 最新の改訂の中身 */
  data: Record<string, unknown>;
  reviewable: boolean;
  /** 見る人がその提出を Access で読めるか */
  readable: boolean;
};

export const fetchRequirementSubmissionsTable = (
  requirementId: string,
): Promise<RequirementSubmissionRow[]> =>
  v1<RequirementSubmissionRow[]>(
    `/requirements/${encodeURIComponent(requirementId)}/submissions-table`,
  );

// ───────── 一括承認（POST /reviews/bulk-approve） ─────────

export type BulkApproveItem = {
  submissionId: string;
  ok: boolean;
  /** 失敗の種類（問題の type と同じ） */
  error?: string;
};

export type BulkApproveResult = {
  jobId: string;
  approved: number;
  failed: number;
  items: BulkApproveItem[];
};

/** 1件ずつ認可を確かめ、できないものは理由つきで結果に出す。最大500件 */
export const bulkApproveSubmissions = (submissionIds: string[]): Promise<BulkApproveResult> =>
  v1<BulkApproveResult>('/reviews/bulk-approve', 'POST', { submissionIds });

// ───────── 年度の一覧（状況の年度の選択） ─────────

export type FiscalYearRef = {
  id: string;
  number: number;
  name: string;
  status: 'prep' | 'session' | 'closed' | 'archived';
  isCurrent: boolean;
};

/** 回の新しい順 */
export const fetchFiscalYears = (): Promise<FiscalYearRef[]> =>
  v1<FiscalYearRef[]>('/fiscal-years');
