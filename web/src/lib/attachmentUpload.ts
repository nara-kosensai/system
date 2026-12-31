import { ProblemError } from './auth';
import type { AttachedFile, PresignResponse } from './submissions';

/** 添付の送信に使う API の口（submissionApi が満たす。テストで差し替える） */
export type AttachmentApi = {
  presignFile: (body: {
    name: string;
    size: number;
    contentType?: string;
  }) => Promise<PresignResponse>;
  completeFile: (id: string) => Promise<AttachedFile>;
  uploadFile: (body: { name: string; contentBase64: string }) => Promise<AttachedFile>;
};

/**
 * 添付を送る（11-FR-50）。R2 が使えるときは署名付き PUT で直接 R2 へ送り、complete で検めてもらう。
 * 使えない（R2 がない）ときは、従来の直接の送信（base64）。
 * 送れなかったときだけ直接の送信に戻す。送り方の要求が 4xx（種類や大きさが違う等）なら、そのまま失敗にする。
 */
export async function uploadAttachment(
  file: File,
  api: AttachmentApi,
  toBase64: (file: Blob) => Promise<string>,
): Promise<AttachedFile> {
  const name = file.name.slice(0, 200);
  let plan: PresignResponse | undefined;
  try {
    plan = await api.presignFile({
      name,
      size: file.size,
      contentType: file.type || undefined,
    });
  } catch (e) {
    if (e instanceof ProblemError && e.status >= 400 && e.status < 500) throw e;
    plan = undefined; // 送り方が分からないときは直接の送信に戻す
  }
  if (plan?.mode === 'presigned' && plan.url && plan.fileId) {
    // R2 に届かなかった（通信エラー）ときは undefined のまま、下の直接の送信に戻す
    const res = await fetch(plan.url, {
      method: 'PUT',
      headers: plan.headers ?? {},
      body: file,
      credentials: 'omit',
    }).catch(() => undefined);
    // 送れたものだけ検めてもらう。検める側の失敗（409 など）はそのまま返す（直接の送信で二重にしない）
    if (res?.ok) return api.completeFile(plan.fileId);
  }
  return api.uploadFile({ name, contentBase64: await toBase64(file) });
}
