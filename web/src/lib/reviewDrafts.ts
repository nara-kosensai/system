/**
 * 審査の下書き（11-FR-37・38）の型と通信。今の段の担当が、段の中で共有して書く下書き。
 * 判断か公開で、下書きのコメントは提出者に公開される（それまでは審査者だけが見る）。
 * 画面（components/forms/ReviewDrafts.tsx）から使う。409・412 は ConflictError にする（reviewScreen.ts と同じ）。
 */
import { ProblemError, v1 } from '@/lib/auth';
import { ConflictError } from '@/lib/draftSaver';

const enc = encodeURIComponent;
const ifMatch = (version: number) => ({ 'If-Match': `"${version}"` });

/** 文の一部と、その部分を書いた人（並べてつなぐと全体になる）。personId は見る人が審査者か管理者のときだけ */
export type TextSegment = {
  text: string;
  personId?: string;
  name: string;
  /** 見る人が書いたもの */
  mine: boolean;
};

/** 下書きを編集した人（新しい順。消しただけの人も含む） */
export type ReviewDraftEditor = {
  personId?: string;
  name: string;
  mine: boolean;
  /** 最後に編集した時刻 */
  at: string;
};

export type ReviewDraft = {
  id: string;
  /** reason は差し戻し・却下の理由（段に一つ） */
  kind: 'comment' | 'reason';
  /** JSON Pointer。空は全体 */
  pointer: string;
  /** 返信の下書きなら、返信先の根のコメント */
  parentId?: string;
  body: string;
  version: number;
  segments: TextSegment[];
  editors: ReviewDraftEditor[];
  createdAt: string;
  updatedAt: string;
};

export type ReviewDraftList = {
  /** 見る人が今の段の担当で、審査中（書ける） */
  canEdit: boolean;
  stagePosition: number;
  /** 作った順 */
  items: ReviewDraft[];
};

export type CreateReviewDraftBody = {
  kind: 'comment' | 'reason';
  pointer?: string;
  parentId?: string;
  body: string;
};

/** 版が違う・もう審査中でない（409・412）は ConflictError にする。ほかは、そのまま投げる */
const asConflict = (e: unknown): never => {
  if (e instanceof ProblemError && (e.status === 409 || e.status === 412))
    throw new ConflictError();
  throw e;
};

export const reviewDraftApi = {
  list: (submissionId: string): Promise<ReviewDraftList> =>
    v1<ReviewDraftList>(`/submissions/${enc(submissionId)}/review-drafts`),
  create: (submissionId: string, body: CreateReviewDraftBody): Promise<ReviewDraft> =>
    v1<ReviewDraft>(`/submissions/${enc(submissionId)}/review-drafts`, 'POST', body).catch(
      asConflict,
    ),
  update: (id: string, version: number, body: string): Promise<ReviewDraft> =>
    v1<ReviewDraft>(`/review-drafts/${enc(id)}`, 'PUT', { body }, ifMatch(version)).catch(
      asConflict,
    ),
  remove: (id: string, version: number): Promise<void> =>
    v1<void>(`/review-drafts/${enc(id)}`, 'DELETE', undefined, ifMatch(version)).catch(asConflict),
  /** 下書きのコメントを、判断を待たずに公開する（コメントだけ。下書きは消える） */
  publish: (id: string, version: number): Promise<void> =>
    v1<void>(`/review-drafts/${enc(id)}/publish`, 'POST', undefined, ifMatch(version)).catch(
      asConflict,
    ),
};

/** 書いた人ごとの色分けの鍵（personId が無ければ名前。見えない人は一つにまとめる） */
export const authorKeyOf = (s: TextSegment): string => s.personId ?? `name:${s.name}`;

/** 文の中に出てくる書いた人（最初に出た順。重複は除く。色分けと凡例に使う） */
export function authorsOf(segments: TextSegment[]): { key: string; name: string; mine: boolean }[] {
  const seen = new Map<string, { key: string; name: string; mine: boolean }>();
  for (const s of segments) {
    const key = authorKeyOf(s);
    if (!seen.has(key)) seen.set(key, { key, name: s.name, mine: s.mine });
  }
  return [...seen.values()];
}

/** 部分をつないだ本文（body と同じになる） */
export const segmentsText = (segments: TextSegment[]): string =>
  segments.map((s) => s.text).join('');
