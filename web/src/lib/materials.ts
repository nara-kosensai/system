/** 団体に見せる資料（SPEC-25）の API と、画面の純粋な計算。 */
import type { components } from '@/lib/api/schema';
import { isNoticeFileName, noticeAttachmentOf, NOTICE_MAX_BYTES } from '@/lib/announcements';
import { uploadAttachment } from '@/lib/attachmentUpload';
import { ProblemError, v1 } from '@/lib/auth';
import { TARGET_KIND_OPTIONS } from '@/lib/documentsAdmin';
import type { NoticeAttachment } from '@/lib/inbox';
import { submissionApi, type AttachedFile } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

export type Material = components['schemas']['Material'];
export type MaterialDetail = components['schemas']['MaterialDetail'];
export type MaterialContent = components['schemas']['MaterialContent'];
export type ParticipationMaterial = components['schemas']['ParticipationMaterial'];
export type ParticipationMaterials = components['schemas']['ParticipationMaterials'];

const enc = encodeURIComponent;
export const materialApi = {
  list: (fiscalYearId: string) =>
    v1<{ items: Material[] }>(`/materials?fiscalYearId=${enc(fiscalYearId)}`),
  get: (id: string) => v1<MaterialDetail>(`/materials/${enc(id)}`),
  create: (body: components['schemas']['CreateMaterialRequest']) =>
    v1<{ id: string }>('/materials', 'POST', body),
  update: (id: string, body: MaterialContent) => v1<void>(`/materials/${enc(id)}`, 'PUT', body),
  replace: (id: string, body: components['schemas']['ReplaceMaterialRequest']) =>
    v1<void>(`/materials/${enc(id)}/versions`, 'POST', body),
  remove: (id: string) => v1<void>(`/materials/${enc(id)}`, 'DELETE'),
  forOrg: (participationId: string) =>
    v1<ParticipationMaterials>(`/participations/${enc(participationId)}/materials`),
  confirm: (participationId: string, id: string, version: number) =>
    v1<void>(`/participations/${enc(participationId)}/materials/${enc(id)}/confirm`, 'POST', {
      version,
    }),
};

export const EMPTY_MATERIAL: MaterialContent = {
  title: '',
  description: '',
  targetKinds: TARGET_KIND_OPTIONS.map((o) => o.value),
  targetConditions: [],
  askConfirm: false,
};

/** 編集を始めるときの内容 */
export const contentOf = (m: Material): MaterialContent => ({
  title: m.title,
  description: m.description,
  targetKinds: m.targetKinds,
  targetConditions: m.targetConditions,
  askConfirm: m.askConfirm,
});

/** 団体が、まだ今の版を確認していないか */
export const needsConfirm = (m: ParticipationMaterial) => m.askConfirm && !m.confirmedAt;

const POLL_MS = 3000;
const POLL_MAX = 40;

/** ファイルを上げ、検査が済むまで待つ（2分まで）。使えないときは、画面に出す文のエラーにする */
export async function uploadMaterialFile(
  file: File,
  toBase64: (file: Blob) => Promise<string>,
): Promise<NoticeAttachment> {
  const T = TEXTS.materials.fileFailed;
  if (!isNoticeFileName(file.name)) throw new Error(T.type);
  if (file.size > NOTICE_MAX_BYTES) throw new Error(T.large);
  const waiting = (f: AttachedFile) => f.status === 'pending' || f.status === 'scanning';
  let up: AttachedFile;
  try {
    up = await uploadAttachment(file, submissionApi, toBase64);
    for (let n = 0; n < POLL_MAX && waiting(up); n++) {
      await new Promise((r) => setTimeout(r, POLL_MS));
      up = await submissionApi.file(up.id);
    }
  } catch (e) {
    const status = e instanceof ProblemError ? e.status : 0;
    throw new Error(status === 413 ? T.large : status >= 400 && status < 500 ? T.type : T.failed, {
      cause: e,
    });
  }
  if (up.status !== 'clean') throw new Error(up.status === 'rejected' ? T.rejected : T.failed);
  return noticeAttachmentOf(up);
}
