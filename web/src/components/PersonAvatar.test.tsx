// @vitest-environment jsdom
import { cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { forgetPersonPhotoUrls } from '@/lib/personPhotos';
import { PersonAvatar } from './PersonAvatar';

const url = (id: string) => `/api/v1/people/${id}/photo?v=1`;

/** 写真のある人（has）だけを返す偽の API */
function stubLookup(has: string[], ok = true) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    const { personIds } = JSON.parse(init?.body as string) as { personIds: string[] };
    const list = personIds
      .filter((id) => has.includes(id))
      .map((id) => ({ personId: id, url: url(id) }));
    return Promise.resolve(new Response(JSON.stringify(list), { status: ok ? 200 : 500 }));
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('PersonAvatar（人のアイコン）', () => {
  beforeEach(() => {
    forgetPersonPhotoUrls();
    vi.stubGlobal(
      'Image',
      class {
        onload: (() => void) | null = null;
        set src(_v: string) {
          queueMicrotask(() => this.onload?.());
        }
      },
    );
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('一覧の全員を1回で引き、写真のある人だけ写真にする', async () => {
    const fetchMock = stubLookup(['a']);
    const { container } = render(
      <>
        <PersonAvatar personId="a" name="山田" />
        <PersonAvatar personId="b" name="佐藤" />
        <PersonAvatar personId="a" name="山田" />
      </>,
    );
    await waitFor(() => expect(container.querySelectorAll('img')).toHaveLength(2));
    expect(container.querySelector('img')?.getAttribute('src')).toBe(url('a'));
    expect(container.textContent).toBe('佐');
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('ID がない人は通信せず、頭文字を出す', () => {
    const fetchMock = stubLookup([]);
    const { container } = render(<PersonAvatar name="山田" />);
    expect(container.textContent).toBe('山');
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('取れなくても頭文字のまま。次に出すときに取り直す', async () => {
    const failed = stubLookup(['a'], false);
    const { container, unmount } = render(<PersonAvatar personId="a" name="山田" />);
    await waitFor(() => expect(failed).toHaveBeenCalledTimes(1));
    expect(container.textContent).toBe('山');
    await new Promise((r) => setTimeout(r, 0));
    unmount();
    stubLookup(['a']);
    const again = render(<PersonAvatar personId="a" name="山田" />);
    await waitFor(() => expect(again.container.querySelector('img')).not.toBeNull());
  });
});
