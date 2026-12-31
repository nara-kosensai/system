/**
 * 審査待ちと審査の画面の取得・操作・順番の決まり（11-FR-30〜43）。
 * 画面（routes/review/）から使う。型と取得の関数は lib/reviews.ts、提出の型と保存は lib/submissions.ts。
 * 判断・審査者の項目の保存・審査を開くのは If-Match（読んだ版）つき。409・412 は ConflictError にして、画面が取り直す。
 */
import { ProblemError, v1, v1Status } from './auth';
import { ConflictError } from './draftSaver';
import {
  fetchMyReviews,
  fetchReviewContext,
  type ReviewContext,
  type ReviewDecision,
  type ReviewItem,
  type ReviewRecord,
} from './reviews';
import { submissionApi, type Revision, type Submission, type SubmissionForm } from './submissions';
import { TEXTS } from './texts';

const T = TEXTS.reviewScreen;

/** 審査の画面の1回分の中身（loader と、取り直しで同じものを使う） */
export type ReviewPage = {
  /** 審査の文脈（参加・段・審査者の項目の書きかけ・判断の履歴） */
  ctx: ReviewContext;
  /** 様式（項目の形と並び） */
  form: SubmissionForm;
  /** 提出の状態と版（中身の data は使わない。団体の直しかけの下書きを出さないため） */
  sub: Submission;
  /** 改訂（番号の順）。画面に出すのは最後の版 */
  revisions: Revision[];
  /** 自分の審査待ちの一覧（今の年度・サーバーの順） */
  queue: ReviewItem[];
};

const enc = encodeURIComponent;
const ifMatch = (version: number) => ({ 'If-Match': `"${version}"` });

/** 版が違う・もう審査中でない（409・412）は ConflictError にする。ほかは、そのまま投げる */
const asConflict = (e: unknown): never => {
  if (e instanceof ProblemError && (e.status === 409 || e.status === 412))
    throw new ConflictError();
  throw e;
};

export const reviewApi = {
  /** 審査を開く（submitted → reviewing）。今の段の担当だけ */
  start: (submissionId: string, version: number): Promise<Submission> =>
    v1<Submission>(
      `/submissions/${enc(submissionId)}/review`,
      'POST',
      undefined,
      ifMatch(version),
    ).catch(asConflict),
  /** 判断する。差し戻し・却下は理由が必須（画面で確かめてから送る） */
  decide: (
    submissionId: string,
    version: number,
    decision: ReviewDecision,
    reason?: string,
  ): Promise<Submission> =>
    v1<Submission>(
      `/submissions/${enc(submissionId)}/reviews`,
      'POST',
      reason === undefined ? { decision } : { decision, reason },
      ifMatch(version),
    ).catch(asConflict),
  /** 審査者だけが書く項目を保存する（reviewing の間だけ）。返りは提出（新しい版） */
  saveReviewerData: (
    submissionId: string,
    version: number,
    data: Record<string, unknown>,
  ): Promise<Submission> =>
    v1<Submission>(
      `/submissions/${enc(submissionId)}/reviewer-data`,
      'PUT',
      { data },
      ifMatch(version),
    ).catch(asConflict),
  /** コメントのスレッドを解決にする（根のコメントだけ） */
  resolveComment: (commentId: string): Promise<void> =>
    v1<void>(`/comments/${enc(commentId)}/resolve`, 'POST'),
  /**
   * 承認の取り消し（管理者・二人の別の管理者が要る。11-FR-25）。
   * 一人目は依頼を残す（202 → pending）。二人目が承認すると取り消す（200 → revoked）。
   */
  revokeApproval: async (submissionId: string, reason?: string): Promise<RevokeOutcome> => {
    const { status, body } = await v1Status<Submission | RevokeRequest>(
      `/submissions/${enc(submissionId)}/revoke-approval`,
      'POST',
      reason === undefined ? {} : { reason },
    );
    if (status === 202) return { kind: 'pending', request: body as RevokeRequest };
    return { kind: 'revoked', submission: body as Submission };
  },
};

/** 承認の取り消しの依頼（一人目が残したもの。二人目の承認を待っている） */
export type RevokeRequest = {
  requestedBy: string;
  reason: string;
  at: string;
};

export type RevokeOutcome =
  { kind: 'pending'; request: RevokeRequest } | { kind: 'revoked'; submission: Submission };

/** 審査の画面の中身を、サーバーから全部取り直す（画面の loader と、版の食い違いのあとに使う） */
export async function fetchReviewPage(submissionId: string): Promise<ReviewPage> {
  try {
    // 版（sub）を先に取る。途中で再提出されても、判断は古い版になって断られる（見ていない改訂に判断しない）
    const sub = await submissionApi.get(submissionId);
    const [ctx, current, revisions, queue] = await Promise.all([
      fetchReviewContext(submissionId),
      submissionApi.form(submissionId),
      submissionApi.revisions(submissionId),
      fetchMyReviews(),
    ]);
    // 見せるのは最新の改訂なので、様式もその版にする（差し戻しのあとに、フォームが更新されていることがある）
    const last = revisions[revisions.length - 1];
    const form =
      last?.formVersionId && last.formVersionId !== current.formVersionId
        ? await submissionApi.form(submissionId, last.number)
        : current;
    return { ctx, form, sub, revisions, queue };
  } catch (e) {
    // 管理者でも段の担当でもない人には、ほかの提出と同じ 404 を返す
    if (e instanceof ProblemError && e.status === 404)
      throw new Response('Not Found', { status: 404 });
    throw e;
  }
}

/** 審査の画面の loader。request は読み直しの判断に使わない（絞り込みは画面が URL から読む） */
export function loadReview(submissionId: string, _request?: Request): Promise<ReviewPage> {
  return fetchReviewPage(submissionId);
}

/** 審査の画面を開いた元の画面（リンクの state で渡す。絞り込みを保ったまま戻るため） */
export type ReviewBack = { to: string; label: string };

/**
 * 審査の画面の「戻る」の行き先。開いた元の画面が分かればそこ、なければ審査待ちの一覧。
 * 審査待ちを開けない人（審査の担当でないスタッフ）は、提出の状況。
 */
export function reviewBackOf(state: unknown, search: string, canOpenQueue: boolean): ReviewBack {
  const back = (state as { back?: ReviewBack } | null)?.back;
  if (back?.to.startsWith('/review/')) return back;
  return canOpenQueue
    ? { to: `/review${search}`, label: TEXTS.review.queue }
    : { to: '/review/status', label: TEXTS.review.submissionStatus };
}

/** 審査の一覧の loader（今の年度。URL の state で審査待ち・直し待ち・終わったを選ぶ） */
export function loadQueue(request?: Request): Promise<ReviewItem[]> {
  const raw = request ? new URL(request.url).searchParams.get('state') : null;
  const state = raw === 'fixing' || raw === 'done' ? raw : undefined;
  return fetchMyReviews(undefined, state);
}

// ───────── 順番と判断の決まり（画面から切り離した純粋な計算） ─────────

export type QueueFilter = { requirement?: string | null };

/** 審査待ちの絞り込み（フォーム。URL の値をそのまま使う。空は全部） */
export function filterQueue(items: ReviewItem[], f: QueueFilter): ReviewItem[] {
  return items.filter((i) => !f.requirement || i.requirementId === f.requirement);
}

/**
 * 今の提出の前後の審査待ち。prev・next は一覧の並びでの隣（j・k で使う）。
 * after は判断のあとに移る先（今の提出より後ろ、なければ前の、今の提出以外の最初）。
 */
export function queueNeighbors(
  items: ReviewItem[],
  submissionId: string,
): { prev: ReviewItem | null; next: ReviewItem | null; after: ReviewItem | null } {
  const idx = items.findIndex((i) => i.submissionId === submissionId);
  if (idx < 0) return { prev: null, next: null, after: items[0] ?? null };
  const rest = [...items.slice(idx + 1), ...items.slice(0, idx)];
  return {
    prev: items[idx - 1] ?? null,
    next: items[idx + 1] ?? null,
    after: rest[0] ?? null,
  };
}

/** 審査者が今の提出に判断できるか（担当で、審査が始まっていて、自分がまだ承認していない） */
export function canDecide(ctx: ReviewContext, status: string): boolean {
  return ctx.canReview && (status === 'submitted' || status === 'reviewing') && !ctx.approvedByMe;
}

/** 審査者だけが書く項目を今入力できるか（審査中の間だけ。承認したあとは読むだけ） */
export function reviewerEditable(ctx: ReviewContext, status: string): boolean {
  return ctx.canReview && status === 'reviewing' && !ctx.approvedByMe;
}

/** 差し戻し・却下の理由。空（空白だけ）と、長すぎるもの（2000 字超）は送らない */
export function reasonError(reason: string): string | null {
  const t = reason.trim();
  if (t === '') return TEXTS.common.enterReason;
  if (reason.length > 2000) return T.reasonLengthError;
  return null;
}

/** 画面に出す中身。最後の版の値に、この版の判断で残った審査者の項目（前の段の分）、今の書きかけの順に重ねる */
export function displayData(
  revision: Revision | null,
  reviewerData: Record<string, unknown>,
  reviews: ReviewRecord[] = [],
): Record<string, unknown> {
  // reviews は新しい順。古いものから重ねる
  const decided = reviews
    .filter((r) => r.revisionNumber === revision?.number)
    .reduceRight<Record<string, unknown>>((acc, r) => ({ ...acc, ...r.reviewerData }), {});
  return { ...(revision?.data ?? {}), ...decided, ...reviewerData };
}

/** 最後の版と、その前の版（差分に使う。1版しかなければ null） */
export function lastTwoRevisions(revisions: Revision[]): { from: number; to: number } | null {
  const numbers = revisions.map((r) => r.number).sort((a, b) => a - b);
  const to = numbers[numbers.length - 1];
  const from = numbers[numbers.length - 2];
  if (to === undefined || from === undefined) return null;
  return { from, to };
}
