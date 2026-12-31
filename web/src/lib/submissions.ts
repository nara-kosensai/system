/**
 * フォームの提出（11-FR-20〜24・40・41）。KOS の API の /submissions・/files・/participations/{id}/submission-summaries。
 * 型はサーバーの契約（services/system/api/openapi.yaml）に合わせて手で書く。
 * 下書きの保存は If-Match（読んだ版）つき。412 は ConflictError にして、画面が選ばせる。
 */
import { v1, ProblemError } from './auth';
import { ConflictError } from './draftSaver';
import type { TextSegment } from './reviewDrafts';
import { asNode, fieldsOf, pruneForSend, fileIdsOf, type FieldSpec } from './forms/schema';
import {
  fetchSubmissionSummaries,
  needsAction,
  roleLabel,
  type SubmissionStatus,
  type SubmissionSummary,
} from './orgs';
import { TEXTS } from './texts';

const T = TEXTS.submissions;

export type { SubmissionStatus, SubmissionSummary };

/** GET /submissions/{id}/form（様式・値の印） */
export type SubmissionForm = {
  submissionId: string;
  requirementId: string;
  participationId: string;
  name: string;
  /** 様式の型（11-FR-01）。custom は JSON の専用画面 */
  formKind: 'form' | 'file' | 'custom';
  required: boolean;
  dueAt?: string;
  latePolicy: string;
  respondentScope: 'participation' | 'member';
  formVersionId: string;
  schema: Record<string, unknown>;
  uiSchema: Record<string, unknown>;
  canEdit: boolean;
  /** 審査の段の数。0 なら提出で回答済みになり、締切まで直せる */
  stageCount: number;
  /** 提出の前に確認が要る役割（空なら確認なし） */
  confirmRoles: string[];
};

/** GET /submissions/{id}（提出の中身。版は If-Match に使う） */
export type Submission = {
  id: string;
  participationId: string;
  requirementId: string;
  respondentId?: string;
  status: SubmissionStatus;
  reason?: string;
  currentStage: number;
  late: boolean;
  version: number;
  data: Record<string, unknown>;
  fileIds: string[];
  submittedAt?: string;
  decidedAt?: string;
  updatedAt: string;
  /** 提出の様式の版（公開後に直した版なら、新しい版の id） */
  formVersionId: string;
  /** 提出の前の確認が始まっているか（確認中は編集できない） */
  confirming: boolean;
  /** 最後に下書きを保存した人の名前（団体で共有する下書き） */
  draftUpdatedByName?: string;
};

/** 確認の対象者1人分（同じ人は一人一回。役割は持っている役割の全部） */
export type Confirmer = {
  personId: string;
  name: string;
  roles: string[];
  /** この人が確認するときに同意する宣誓の文（役割の宣誓をすべて。11-FR-85） */
  pledges: string[];
  confirmedAt?: string;
};

/** GET /submissions/{id}/confirmation */
export type SubmissionConfirmation = {
  confirming: boolean;
  /** 確認中の版（Submission.version と同じ。If-Match に使う） */
  version: number;
  startedAt?: string;
  startedByName?: string;
  confirmers: Confirmer[];
  /** 人のいない役割（確認を始められない理由） */
  missingRoles: string[];
  /** 自分がまだ確認していない対象者で、確認中のとき */
  canConfirm: boolean;
  complete: boolean;
};

export type AttachedFile = {
  id: string;
  name: string;
  /** 送信の前（署名付き PUT の予約のあいだ）は空 */
  kind: string;
  size: number;
  sha256: string;
  status: 'pending' | 'scanning' | 'clean' | 'rejected';
  encrypted: boolean;
  previewStatus: string;
  /** 画像のサムネイルがあるか */
  hasThumbnail?: boolean;
};

/** 添付の送り方（POST /files:presign の応答）。presigned なら url に PUT してから complete を呼ぶ */
export type PresignResponse = {
  mode: 'presigned' | 'direct';
  reason?: 'not-configured';
  fileId?: string;
  method?: 'PUT';
  url?: string;
  /** 送るときのヘッダー（署名に含まれるもの。そのまま付ける） */
  headers?: Record<string, string>;
  expiresAt?: string;
};

/** 提出の前に確認した人の記録（同意した宣誓の文と一緒に、提出した版に残る。11-FR-85） */
export type RevisionConfirmation = {
  personId: string;
  name: string;
  roles: string[];
  confirmedAt: string;
  pledges: string[];
};

export type Revision = {
  number: number;
  data: Record<string, unknown>;
  fileIds: string[];
  submittedBy: string;
  submittedAt: string;
  /** 提出したときの様式の版 */
  formVersionId?: string;
  /** 提出の前の確認の記録（確認が要らなければ空） */
  confirmations: RevisionConfirmation[];
};

export type SubmissionChange = {
  pointer: string;
  kind: 'added' | 'removed' | 'changed';
  old?: unknown;
  new?: unknown;
};

/**
 * コメント。審査の側の書いた人（authorId・authorName・segments）は、見る人が管理者か審査の担当のときだけ来る。
 * 提出者には審査者の名前を出さない（「審査者」とだけ出る）。
 */
export type SubmissionComment = {
  id: string;
  revisionId: string;
  pointer: string;
  parentId?: string;
  authorId?: string;
  authorSide: 'submitter' | 'reviewer';
  /** 見る人が書いたもの */
  mine: boolean;
  authorName?: string;
  /** 部分ごとの書いた人（審査の側のコメントで、見る人が管理者か審査の担当のときだけ） */
  segments?: TextSegment[];
  body: string;
  resolvedAt?: string;
  createdAt: string;
};

/** 添付の上限（11-FR-50。サーバーと同じ 20 MiB） */
export const MAX_FILE_BYTES = 20 * 1024 * 1024;

/** 対応が要るもの（0）→ 審査中（1）→ 済み（2）。同じ組の中はサーバーの順（締切の早い順）のまま */
export function groupOf(status: SubmissionStatus): 0 | 1 | 2 {
  if (needsAction({ status })) return 0;
  if (status === 'submitted' || status === 'reviewing') return 1;
  return 2;
}

/** 確認の役割の名前（担当教員は participation_advisor。役割の表にないので、ここで名前を与える） */
export const confirmRoleLabel = (role: string): string =>
  role === 'supervising_teacher' ? T.confirmAdvisorRole : roleLabel(role);

export function isClosed(dueAt: string | undefined, now = Date.now()): boolean {
  return dueAt !== undefined && now > Date.parse(dueAt);
}

/** 編集できるか。canEdit（役割）と状態で決める。審査のないものは、回答済みでも締切前なら直せる（11-FR-73） */
export function editableOf(
  form: SubmissionForm,
  status: SubmissionStatus,
  now = Date.now(),
): boolean {
  if (!form.canEdit) return false;
  if (status === 'not_started' || status === 'draft' || status === 'returned') return true;
  return status === 'approved' && form.stageCount === 0 && !isClosed(form.dueAt, now);
}

/** 締切後に提出を受け付けるか（latePolicy が reject のときは出さない） */
export function canSubmitNow(form: SubmissionForm, now = Date.now()): boolean {
  return !(isClosed(form.dueAt, now) && form.latePolicy === 'reject');
}

// ───────── 通信 ─────────

const ifMatch = (version: number) => ({ 'If-Match': `"${version}"` });

/** 確認が始まったため保存できなかった（409 confirming）。版の食い違いの扱いに従い、画面は確認中の表示にする */
export class ConfirmingError extends ConflictError {}

export const submissionApi = {
  get: (id: string) => v1<Submission>(`/submissions/${encodeURIComponent(id)}`),
  /** 指摘を「直した」にする（団体が直したあと。根のコメントだけ） */
  resolveComment: (commentId: string) =>
    v1<void>(`/comments/${encodeURIComponent(commentId)}/resolve`, 'POST'),
  /** 様式。revision を渡すと、その改訂を提出したときの版 */
  form: (id: string, revision?: number) =>
    v1<SubmissionForm>(
      `/submissions/${encodeURIComponent(id)}/form${revision ? `?revision=${revision}` : ''}`,
    ),
  /** 下書きを保存する。成功は新しい版。版が違えば ConflictError */
  saveDraft: (id: string, version: number, data: unknown, fileIds: string[]): Promise<number> =>
    v1<Submission>(
      `/submissions/${encodeURIComponent(id)}/draft`,
      'PUT',
      { data, fileIds },
      ifMatch(version),
    )
      .then((s) => s.version)
      .catch((e: unknown) => {
        if (e instanceof ProblemError && e.status === 412) throw new ConflictError();
        if (e instanceof ProblemError && e.status === 409 && e.problem === 'confirming')
          throw new ConfirmingError();
        throw e;
      }),
  /** 未着手の提出を下書きにする（台帳の値を x-prefill の項目に入れる。11-FR-03） */
  open: (id: string) => v1<Submission>(`/submissions/${encodeURIComponent(id)}/open`, 'POST'),
  submit: (id: string, version: number) =>
    v1<Submission>(
      `/submissions/${encodeURIComponent(id)}/submit`,
      'POST',
      undefined,
      ifMatch(version),
    ),
  withdraw: (id: string, version: number) =>
    v1<Submission>(
      `/submissions/${encodeURIComponent(id)}/withdraw`,
      'POST',
      undefined,
      ifMatch(version),
    ),
  revisions: (id: string) => v1<Revision[]>(`/submissions/${encodeURIComponent(id)}/revisions`),
  diff: (id: string, from: number, to: number) =>
    v1<SubmissionChange[]>(`/submissions/${encodeURIComponent(id)}/diff?from=${from}&to=${to}`),
  comments: (id: string) =>
    v1<SubmissionComment[]>(`/submissions/${encodeURIComponent(id)}/comments`),
  /** 前の改訂のコメント（再提出の審査で、前回の指摘が直ったかを出す） */
  previousComments: (id: string) =>
    v1<SubmissionComment[]>(`/submissions/${encodeURIComponent(id)}/previous-comments`),
  addComment: (id: string, body: { pointer: string; parentId?: string; body: string }) =>
    v1<{ id: string }>(`/submissions/${encodeURIComponent(id)}/comments`, 'POST', body),
  /** 送り方を決める（R2 があれば署名付き PUT。R2 がないときは direct） */
  presignFile: (body: { name: string; size: number; contentType?: string }) =>
    v1<PresignResponse>('/files:presign', 'POST', body),
  /** 署名付き PUT で送った中身を検めさせる（検査の状態が返る） */
  completeFile: (id: string) =>
    v1<AttachedFile>(`/files/${encodeURIComponent(id)}/complete`, 'POST'),
  /** 直接の送信（中身を base64 で。R2 がないとき） */
  uploadFile: (body: { name: string; contentBase64: string }) =>
    v1<AttachedFile>('/files', 'POST', body),
  file: (id: string) => v1<AttachedFile>(`/files/${encodeURIComponent(id)}`),
  /** 検査を通ったファイルの中身（base64）。part=preview は docx・xlsx の PDF の見本（まだなければ 404 preview-not-ready） */
  content: (id: string, part: 'file' | 'preview' = 'file') =>
    v1<{ file: AttachedFile; contentBase64: string }>(
      `/files/${encodeURIComponent(id)}/content?part=${part}`,
    ),
  /** 確認の状態（確認中は版・対象者・未確認の役割）。対象者は提出を読める */
  confirmation: (id: string) =>
    v1<SubmissionConfirmation>(`/submissions/${encodeURIComponent(id)}/confirmation`),
  /** 確認を始める（書ける人。提出と同じ検査を通す。人のいない役割があれば 409 confirmer-missing） */
  startConfirmation: (id: string, version: number) =>
    v1<Submission>(
      `/submissions/${encodeURIComponent(id)}/confirmation/start`,
      'POST',
      undefined,
      ifMatch(version),
    ),
  /** 確認をやめて編集に戻す（確認の記録は消える） */
  cancelConfirmation: (id: string, version: number) =>
    v1<Submission>(
      `/submissions/${encodeURIComponent(id)}/confirmation/cancel`,
      'POST',
      undefined,
      ifMatch(version),
    ),
  /**
   * 自分が確認した（対象者本人だけ。同じ人の二度目は成功扱い）。pledges は同意した宣誓の文（自分の pledges をすべて含む）。
   * 足りなければ 409 pledges-required
   */
  confirm: (id: string, version: number, pledges: string[]) =>
    v1<SubmissionConfirmation>(
      `/submissions/${encodeURIComponent(id)}/confirmation/confirm`,
      'POST',
      { pledges },
      ifMatch(version),
    ),
};

/** 応答のヘッダー（RFC 5987 の filename*）からファイル名を読む。なければ既定の名前 */
export function fileNameOf(disposition: string | null, fallback: string): string {
  const m = /filename\*=UTF-8''([^;]+)/i.exec(disposition ?? '');
  if (!m?.[1]) return fallback;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return fallback;
  }
}

/** 提出した最新の版の PDF を取る（13-FR-28）。失敗は ProblemError */
export async function fetchSubmissionPdf(id: string): Promise<{ blob: Blob; name: string }> {
  const res = await fetch(`/api/v1/submissions/${encodeURIComponent(id)}/pdf`);
  if (!res.ok) {
    const p = (await res.json().catch(() => ({}))) as { type?: string; title?: string };
    throw new ProblemError(p.title ?? '', res.status, p.type?.split('/').pop() ?? '');
  }
  return {
    blob: await res.blob(),
    name: fileNameOf(res.headers.get('Content-Disposition'), T.answerPdfName),
  };
}

/** 中身をファイルとして保存する。URL は、保存が始まってから片づける（すぐ消すと Safari で失敗する） */
export function saveBlob(name: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export const fileRawHref = (id: string) => `/api/v1/files/${encodeURIComponent(id)}/raw`;
/** Word・Excel の添付の見本（PDF。検査を通ったものだけ。審査の画面で使う） */
export const fileSampleHref = (id: string) => `/api/v1/files/${encodeURIComponent(id)}/preview`;
/** 見本を出せる添付（Word・Excel） */
export const hasSample = (name: string) => /\.(docx|xlsx)$/i.test(name);
export const fileThumbnailHref = (id: string) =>
  `/api/v1/files/${encodeURIComponent(id)}/thumbnail`;
export const templateHref = (formVersionId: string, fileId: string) =>
  `/api/v1/form-versions/${encodeURIComponent(formVersionId)}/templates/${encodeURIComponent(fileId)}`;

/** 提出の一覧（読めるものだけ。サーバーの順）。画面の loader と、提出後の取り直しに使う */
export const loadSubmissions = fetchSubmissionSummaries;

/** 1件の提出（様式と中身）。要件の id から、その人の提出を探す。読めなければ 404 */
export async function loadSubmission(participationId: string, requirementId: string) {
  const list = await loadSubmissions(participationId);
  const summary = list.find((s) => s.requirementId === requirementId);
  if (!summary) throw new Response('Not Found', { status: 404 });
  const [form, first] = await Promise.all([
    submissionApi.form(summary.id),
    submissionApi.get(summary.id),
  ]);
  // 空のフォームは、開いたときに下書きにする（台帳の値を入れる。11-FR-03）
  const submission =
    first.status === 'not_started' && form.canEdit ? await submissionApi.open(summary.id) : first;
  return { summary, form, submission };
}

export type SubmissionPageData = Awaited<ReturnType<typeof loadSubmission>>;

// ───────── 送る内容 ─────────

/**
 * 画面の値から、送る data と fileIds を作る（隠れた項目・審査者の項目は送らない）。
 * fileIds は送る data の添付だけ。様式の版が変わって消えた項目の添付は、ここで外れる。
 */
export function draftPayload(form: SubmissionForm, data: Record<string, unknown>) {
  const pruned = pruneForSend(form.schema, data) as Record<string, unknown>;
  return { data: pruned, fileIds: fileIdsOf(form.schema, pruned) };
}

/** 今の値で項目を組む（画面の部品に渡す） */
export function fieldsFor(form: SubmissionForm, data: Record<string, unknown>): FieldSpec[] {
  return fieldsOf(asNode(form.schema), form.uiSchema, data);
}
