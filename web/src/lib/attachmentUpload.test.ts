// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from './auth';
import { uploadAttachment, type AttachmentApi } from './attachmentUpload';

const clean = {
  id: 'f1',
  name: '誓約書.pdf',
  kind: 'pdf',
  size: 3,
  sha256: 'x',
  status: 'clean' as const,
  encrypted: false,
  previewStatus: 'none',
};

function api(over: Partial<AttachmentApi> = {}): AttachmentApi {
  return {
    presignFile: vi.fn(() =>
      Promise.resolve({
        mode: 'presigned' as const,
        fileId: 'f1',
        method: 'PUT' as const,
        url: 'https://r2.example/b/files/f1?X-Amz-Expires=300',
        headers: { 'Content-Type': 'application/pdf' },
      }),
    ),
    completeFile: vi.fn(() => Promise.resolve(clean)),
    uploadFile: vi.fn(() => Promise.resolve(clean)),
    ...over,
  };
}

const toBase64 = vi.fn(() => Promise.resolve('AAAA'));
const pdf = () => new File(['abc'], '誓約書.pdf', { type: 'application/pdf' });

describe('uploadAttachment（11-FR-50）', () => {
  beforeEach(() => {
    toBase64.mockClear();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('R2 が使えるときは署名付き PUT で送り、complete で検めてもらう（直接の送信は使わない）', async () => {
    const put = vi.fn(() => Promise.resolve(new Response(null, { status: 200 })));
    vi.stubGlobal('fetch', put);
    const a = api();
    const out = await uploadAttachment(pdf(), a, toBase64);
    expect(out).toEqual(clean);
    expect(a.presignFile).toHaveBeenCalledWith({
      name: '誓約書.pdf',
      size: 3,
      contentType: 'application/pdf',
    });
    // 署名に含まれるヘッダーだけを付けて、本文を PUT する
    expect(put).toHaveBeenCalledWith(
      'https://r2.example/b/files/f1?X-Amz-Expires=300',
      expect.objectContaining({
        method: 'PUT',
        headers: { 'Content-Type': 'application/pdf' },
        credentials: 'omit',
      }),
    );
    expect(a.completeFile).toHaveBeenCalledWith('f1');
    expect(a.uploadFile).not.toHaveBeenCalled();
    expect(toBase64).not.toHaveBeenCalled();
  });

  it('R2 に届かなければ（PUT が失敗・通信エラー）直接の送信に戻す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 503 }))),
    );
    const a = api();
    await uploadAttachment(pdf(), a, toBase64);
    expect(a.uploadFile).toHaveBeenCalledTimes(1);
    expect(a.completeFile).not.toHaveBeenCalled();

    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new TypeError('network'))),
    );
    const b = api();
    await uploadAttachment(pdf(), b, toBase64);
    expect(b.uploadFile).toHaveBeenCalledTimes(1);
  });

  it('送り方の要求が通信で失敗（5xx・届かない）したら、直接の送信に戻す', async () => {
    const a = api({ presignFile: vi.fn(() => Promise.reject(new ProblemError('down', 503, 'x'))) });
    await uploadAttachment(pdf(), a, toBase64);
    expect(a.uploadFile).toHaveBeenCalledTimes(1);
  });

  it('送り方の要求が 4xx（種類・大きさの違い）なら、そのまま失敗にする（直接で送り直さない）', async () => {
    const a = api({
      presignFile: vi.fn(() => Promise.reject(new ProblemError('macro', 400, 'file-macro'))),
    });
    await expect(uploadAttachment(pdf(), a, toBase64)).rejects.toBeInstanceOf(ProblemError);
    expect(a.uploadFile).not.toHaveBeenCalled();
  });

  it('complete が 409（送信が終わっていない）なら、その失敗を返す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 200 }))),
    );
    const a = api({
      completeFile: vi.fn(() =>
        Promise.reject(new ProblemError('not yet', 409, 'file-upload-incomplete')),
      ),
    });
    await expect(uploadAttachment(pdf(), a, toBase64)).rejects.toBeInstanceOf(ProblemError);
    expect(a.uploadFile).not.toHaveBeenCalled();
  });

  it('名前は 200 文字までにして送る', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 200 }))),
    );
    const long = 'あ'.repeat(250) + '.pdf';
    const a = api();
    await uploadAttachment(new File(['abc'], long, { type: '' }), a, toBase64);
    expect(a.presignFile).toHaveBeenCalledWith(
      expect.objectContaining({ name: long.slice(0, 200), contentType: undefined }),
    );
  });
});
