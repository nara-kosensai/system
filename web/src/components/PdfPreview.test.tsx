// @vitest-environment jsdom
import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TEXTS } from '@/lib/texts';
import { PdfPreview } from './PdfPreview';

// PDF の描画は jsdom では動かないので、名前と大きさだけ出す
vi.mock('@/components/PdfView', async () => {
  const { createElement } = await import('react');
  return {
    PdfView: ({ data, title }: { data: Uint8Array; title: string }) =>
      createElement('div', null, `PDF:${title}:${data.length}`),
  };
});

describe('PDF を画面の中に出す', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('選んだファイルは、枠（iframe）を使わず、サーバーにも送らずに出す', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const file = new File(['%PDF-'], 'a.pdf', { type: 'application/pdf' });
    const { container } = render(<PdfPreview src={file} title="領収書" />);
    expect(await screen.findByText('PDF:領収書:5')).toBeInTheDocument();
    expect(container.querySelector('iframe')).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('URL は中身を読んで出す', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('%PDF-1')));
    vi.stubGlobal('fetch', fetchMock);
    render(<PdfPreview src="/api/v1/x/pdf" title="領収書" />);
    expect(await screen.findByText('PDF:領収書:6')).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/x/pdf', expect.anything());
  });

  it('読めなければ、その旨を出す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('', { status: 403 }))),
    );
    render(<PdfPreview src="/api/v1/x/pdf" title="領収書" />);
    expect(await screen.findByRole('alert')).toHaveTextContent(TEXTS.pdfView.loadFailed);
  });
});
