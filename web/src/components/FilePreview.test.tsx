// @vitest-environment jsdom
import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError, v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';
import { AttachmentList, FilePreviewDialog } from './FilePreview';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
// PDF の描画は jsdom では動かないので、名前だけ出す
vi.mock('@/components/PdfView', async () => {
  const { createElement } = await import('react');
  return {
    PdfView: ({ title }: { title: string }) => createElement('div', null, `PDF:${title}`),
  };
});

const T = TEXTS.filePreview;
const png = { id: 'f1', name: '案内.png', kind: 'png' as const, size: 2048 };
const docx = { id: 'f2', name: '表.docx', kind: 'docx' as const, size: 4096 };
const file = (over: Record<string, unknown> = {}) => ({
  id: 'x',
  name: 'x',
  kind: 'png',
  size: 1,
  sha256: '',
  status: 'clean',
  encrypted: false,
  previewStatus: 'none',
  ...over,
});

const calls = (path: string) => vi.mocked(v1).mock.calls.filter(([p]) => p === path);

describe('添付の中身を見る', () => {
  const revoke = vi.fn<(url: string) => void>();
  beforeEach(() => {
    vi.clearAllMocks();
    URL.createObjectURL = vi.fn(() => 'blob:test');
    URL.revokeObjectURL = revoke;
  });
  afterEach(() => vi.useRealTimers());

  it('一覧は見る・ダウンロードを出し、ダウンロードは生の中身へ向ける', () => {
    render(<AttachmentList attachments={[png]} />);
    expect(screen.getByRole('button', { name: T.view })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: T.download })).toHaveAttribute(
      'href',
      '/api/v1/files/f1/raw',
    );
  });

  it('画像は Blob の URL で出し、閉じたら URL を片づける', async () => {
    vi.mocked(v1).mockResolvedValue({ file: file(), contentBase64: 'iVBORw0KGgo=' });
    const onClose = vi.fn();
    const { unmount } = render(<FilePreviewDialog file={png} onClose={onClose} />);
    const img = await screen.findByRole('img', { name: '案内.png' });
    expect(img).toHaveAttribute('src', 'blob:test');
    unmount();
    expect(revoke).toHaveBeenCalledWith('blob:test');
  });

  it('HEIC などで img が出せないときは、その旨を出す', async () => {
    vi.mocked(v1).mockResolvedValue({ file: file(), contentBase64: 'AAAA' });
    render(<FilePreviewDialog file={png} onClose={vi.fn()} />);
    fireEvent.error(await screen.findByRole('img', { name: '案内.png' }));
    expect(await screen.findByText(T.heicUnsupported)).toBeInTheDocument();
  });

  it('docx は見本（PDF）を出す', async () => {
    vi.mocked(v1).mockImplementation((path: string) =>
      Promise.resolve(
        path.includes('part=preview') ? { file: file(), contentBase64: 'JVBERi0=' } : undefined,
      ),
    );
    render(<FilePreviewDialog file={docx} onClose={vi.fn()} />);
    expect(await screen.findByText('PDF:表.docx')).toBeInTheDocument();
  });

  it('見本の準備中は、準備の表示を出す（取り直しを待つ）', async () => {
    vi.mocked(v1).mockImplementation((path: string) => {
      if (path.includes('part=preview'))
        return Promise.reject(new ProblemError('', 404, 'preview-not-ready'));
      return Promise.resolve(file({ previewStatus: 'queued' }));
    });
    render(<FilePreviewDialog file={docx} onClose={vi.fn()} />);
    expect(await screen.findByText(T.preparing)).toBeInTheDocument();
  });

  it('見本が作れないときは、ダウンロードを促す', async () => {
    vi.mocked(v1).mockImplementation((path: string) => {
      if (path.includes('part=preview'))
        return Promise.reject(new ProblemError('', 404, 'preview-not-ready'));
      return Promise.resolve(file({ previewStatus: 'failed' }));
    });
    render(<FilePreviewDialog file={docx} onClose={vi.fn()} />);
    expect(await screen.findByText(T.noPreview)).toBeInTheDocument();
    expect(calls('/files/f2')).toHaveLength(1);
  });

  it('読み込みに失敗したら、再試行で取り直す', async () => {
    vi.mocked(v1).mockRejectedValueOnce(new Error('network'));
    vi.mocked(v1).mockResolvedValueOnce({ file: file(), contentBase64: 'iVBORw0KGgo=' });
    const dialog = render(<FilePreviewDialog file={png} onClose={vi.fn()} />);
    expect(await screen.findByText(T.loadFailed)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: T.retry }));
    expect(await screen.findByRole('img', { name: '案内.png' })).toBeInTheDocument();
    expect(within(dialog.container).queryByText(T.loadFailed)).toBeNull();
  });
});
