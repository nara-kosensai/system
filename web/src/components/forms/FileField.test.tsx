// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FieldSpec } from '@/lib/forms/schema';
import { submissionApi } from '@/lib/submissions';
import { FormContext, type FormCtx } from './FormContext';
import { FileField } from './FileField';

vi.mock('@/lib/submissions', async (orig) => ({
  ...(await orig<typeof import('@/lib/submissions')>()),
  submissionApi: {
    presignFile: vi.fn(),
    completeFile: vi.fn(),
    uploadFile: vi.fn(),
    file: vi.fn(),
  },
}));

const api = vi.mocked(submissionApi);

const spec = {
  key: 'contract',
  path: ['contract'],
  pointer: '/contract',
  title: '誓約書',
  kind: 'file-ref',
  node: {},
  ui: {},
  required: false,
  reviewerOnly: false,
} as unknown as FieldSpec;

function ctx(setAt = vi.fn()): FormCtx {
  return {
    data: {},
    editable: true,
    setAt,
    errors: {},
    marked: new Set(),
    formVersionId: 'v1',
  } as unknown as FormCtx;
}

function renderField(setAt = vi.fn()) {
  render(
    <FormContext.Provider value={ctx(setAt)}>
      <FileField spec={spec} value={undefined} readOnly={false} />
    </FormContext.Provider>,
  );
  return setAt;
}

const pick = (file: File) =>
  fireEvent.change(screen.getByLabelText(TEXTS.formFields.fileOf('誓約書')), {
    target: { files: [file] },
  });

const cleanFile = {
  id: 'f1',
  name: '誓約書.pdf',
  kind: 'pdf',
  size: 3,
  sha256: 'x',
  status: 'clean' as const,
  encrypted: false,
  previewStatus: 'none',
};

describe('FileField（添付の送信。11-FR-50）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('署名付き PUT で送り、検査が済んだら添付の値を入れる', async () => {
    const put = vi.fn(() => Promise.resolve(new Response(null, { status: 200 })));
    vi.stubGlobal('fetch', put);
    api.presignFile.mockResolvedValue({
      mode: 'presigned',
      fileId: 'f1',
      method: 'PUT',
      url: 'https://r2.example/b/files/f1?X-Amz-Expires=300',
      headers: { 'Content-Type': 'application/pdf' },
    });
    api.completeFile.mockResolvedValue(cleanFile);
    const setAt = renderField();
    pick(new File(['abc'], '誓約書.pdf', { type: 'application/pdf' }));

    await waitFor(() => expect(setAt).toHaveBeenCalledWith(['contract'], 'f1'));
    expect(put).toHaveBeenCalledTimes(1);
    expect(api.completeFile).toHaveBeenCalledWith('f1');
    expect(api.uploadFile).not.toHaveBeenCalled();
  });

  it('R2 が使えないときは、従来の直接の送信で送る', async () => {
    api.presignFile.mockResolvedValue({ mode: 'direct', reason: 'not-configured' });
    api.uploadFile.mockResolvedValue(cleanFile);
    const setAt = renderField();
    pick(new File(['abc'], '誓約書.pdf', { type: 'application/pdf' }));

    await waitFor(() => expect(setAt).toHaveBeenCalledWith(['contract'], 'f1'));
    expect(api.uploadFile).toHaveBeenCalledWith({ name: '誓約書.pdf', contentBase64: 'YWJj' });
  });

  it('20 MiB を超えるファイルは送らずに断る', async () => {
    renderField();
    const big = new File(['x'], '大きい.pdf', { type: 'application/pdf' });
    Object.defineProperty(big, 'size', { value: 20 * 1024 * 1024 + 1 });
    pick(big);
    expect(await screen.findByText(TEXTS.formFields.fileTooLarge)).toBeTruthy();
    expect(api.presignFile).not.toHaveBeenCalled();
    expect(api.uploadFile).not.toHaveBeenCalled();
  });

  it('送れなかったときは、再度を促す', async () => {
    api.presignFile.mockRejectedValue(new Error('network'));
    api.uploadFile.mockRejectedValue(new Error('network'));
    renderField();
    pick(new File(['abc'], '誓約書.pdf', { type: 'application/pdf' }));
    expect(await screen.findByText(TEXTS.formFields.uploadFailed)).toBeTruthy();
  });
});
