// @vitest-environment jsdom
import { cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { forgetAccountPhotoUrl } from '@/lib/accountPhoto';
import { AccountAvatar } from './AccountAvatar';

/** 読み込みが終わったふりをする画像（Base UI は Image の onload を待ってから img を出す） */
class LoadingImage {
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  set src(_v: string) {
    queueMicrotask(() => this.onload?.());
  }
}

function stubMe(body: unknown, ok = true) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status: ok ? 200 : 500 })),
  );
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('AccountAvatar（アカウントのアイコン）', () => {
  beforeEach(() => {
    forgetAccountPhotoUrl();
    vi.stubGlobal('Image', LoadingImage);
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('写真がなければ、既定の絵（画像は出さない）', async () => {
    const fetchMock = stubMe({ id: 'x', name: '山田' });
    const { container } = render(<AccountAvatar />);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/v1/me'));
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('svg')).not.toBeNull();
  });

  it('写真があれば、その画像を出す（代替文字は空。名前はそばに出すので）', async () => {
    stubMe({ id: 'x', name: '山田', photoUrl: '/api/v1/me/photo?v=1700000000' });
    const { container } = render(<AccountAvatar />);
    await waitFor(() => expect(container.querySelector('img')).not.toBeNull());
    const img = container.querySelector('img');
    expect(img?.getAttribute('src')).toBe('/api/v1/me/photo?v=1700000000');
    expect(img?.getAttribute('alt')).toBe('');
  });

  it('取得に失敗したら、既定の絵のまま（画面は止めない）', async () => {
    stubMe({}, false);
    const { container } = render(<AccountAvatar />);
    await waitFor(() => expect(container.querySelector('svg')).not.toBeNull());
    expect(container.querySelector('img')).toBeNull();
  });
});
