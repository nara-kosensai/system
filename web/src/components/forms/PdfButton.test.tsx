// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fileNameOf } from '@/lib/submissions';
import { PdfButton } from './PdfButton';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const problem = (status: number, type: string) =>
  new Response(JSON.stringify({ type: `/problems/${type}`, title: 'english' }), { status });

describe('PDFを保存', () => {
  it('サーバーのファイル名で保存する', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response('%PDF', {
          headers: {
            'Content-Disposition': `attachment; filename="_"; filename*=UTF-8''${encodeURIComponent('2026年度_販売届.pdf')}`,
          },
        }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);
    URL.createObjectURL = vi.fn(() => 'blob:x');
    let saved = '';
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved = this.download;
    });
    render(<PdfButton submissionId="s 1" />);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.pdfButton.save }));
    await waitFor(() => expect(saved).toBe('2026年度_販売届.pdf'));
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/submissions/s%201/pdf');
  });

  it('変換が未設定のときと、ほかの失敗を分けて伝える', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(problem(503, 'pdf-unavailable'))
        .mockResolvedValueOnce(problem(500, 'internal')),
    );
    render(<PdfButton submissionId="s1" />);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.pdfButton.save }));
    expect(await screen.findByText(TEXTS.pdfButton.notConfigured)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.pdfButton.save }));
    expect(await screen.findByText(TEXTS.formFields.pdfFailed)).toBeTruthy();
  });

  it('ファイル名が読めなければ既定の名前', () => {
    expect(fileNameOf(null, '回答.pdf')).toBe('回答.pdf');
    expect(fileNameOf("attachment; filename*=UTF-8''%E0%A4%A", '回答.pdf')).toBe('回答.pdf');
  });
});
