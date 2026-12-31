// @vitest-environment jsdom
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Me } from '../api';
import { forgetAccountPhotoUrl } from '@/lib/accountPhoto';
import { AccountAvatar } from '@/components/AccountAvatar';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { AccountIconCard } from './AccountIconCard';
import { Settings } from './Settings';

// 設定の画面は、ログインの提供元（entra）で「アカウントのアイコン」を出し分ける
const features = vi.hoisted(() => ({ value: null as null | { entra: boolean } }));
vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  useAuthFeatures: () => features.value,
  logout: vi.fn(),
}));

const me = { id: 1, email: 'a@example.test', name: '山田', isAdmin: false, confirmed: true } as Me;

/** 今の写真（photoUrl）を持つ偽の API。消すと、次の /me から写真が無くなる */
function stubApi(photoUrl?: string, deleteOk = true) {
  let has = photoUrl !== undefined;
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    if (init?.method === 'DELETE') {
      if (deleteOk) has = false;
      return Promise.resolve(new Response(null, { status: deleteOk ? 204 : 500 }));
    }
    return Promise.resolve(
      new Response(JSON.stringify({ id: 'x', name: '山田', ...(has ? { photoUrl } : {}) }), {
        status: 200,
      }),
    );
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

const renderCard = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <AccountIconCard />
    </MemoryRouter>,
  );

describe('アカウントのアイコン（設定）', () => {
  beforeEach(() => {
    forgetAccountPhotoUrl();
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
    features.value = null;
  });

  it('写真がなければ「Microsoftアカウントのアイコンを使用する」だけ。削除ボタンは出さない', async () => {
    stubApi();
    renderCard('/settings');
    const link = await screen.findByRole('link', { name: TEXTS.accountIcon.useMicrosoft });
    expect(link.getAttribute('href')).toBe('/api/v1/auth/photo?next=%2Fsettings');
    expect(screen.queryByRole('button', { name: TEXTS.accountIcon.remove })).toBeNull();
  });

  it('写真があれば「写真を更新」と「削除する」', async () => {
    stubApi('/api/v1/me/photo?v=1');
    renderCard('/settings');
    expect(await screen.findByRole('link', { name: TEXTS.accountIcon.updatePhoto })).toBeTruthy();
    expect(screen.getByRole('button', { name: TEXTS.accountIcon.remove })).toBeTruthy();
  });

  it('消すと DELETE を送り、表示を「使う」に戻す', async () => {
    const user = userEvent.setup();
    const fetchMock = stubApi('/api/v1/me/photo?v=1');
    renderCard('/settings');
    await user.click(await screen.findByRole('button', { name: TEXTS.accountIcon.remove }));
    await waitFor(() =>
      expect(screen.getByRole('link', { name: TEXTS.accountIcon.useMicrosoft })).toBeTruthy(),
    );
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/me/photo', { method: 'DELETE' });
  });

  it('消すと、ほかの場所のアイコンも既定の絵に戻り、取り込みの結果の文言も消える', async () => {
    const user = userEvent.setup();
    stubApi('/api/v1/me/photo?v=1');
    render(
      <MemoryRouter initialEntries={['/settings?photo=ok']}>
        <div data-testid="header">
          <AccountAvatar />
        </div>
        <AccountIconCard />
      </MemoryRouter>,
    );
    const header = screen.getByTestId('header');
    await waitFor(() => expect(header.querySelector('img')).not.toBeNull());
    expect(screen.getByRole('status')).toBeTruthy();
    await user.click(await screen.findByRole('button', { name: TEXTS.accountIcon.remove }));
    await waitFor(() => expect(header.querySelector('img')).toBeNull());
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('消せなかったら、理由を出す', async () => {
    const user = userEvent.setup();
    stubApi('/api/v1/me/photo?v=1', false);
    renderCard('/settings');
    await user.click(await screen.findByRole('button', { name: TEXTS.accountIcon.remove }));
    expect((await screen.findByRole('alert')).textContent).toBe(TEXTS.accountIcon.removeFailed);
  });

  it.each([
    ['ok', TEXTS.accountIcon.result.ok],
    ['none', TEXTS.accountIcon.result.none],
    ['denied', TEXTS.accountIcon.result.denied],
    ['mismatch', TEXTS.accountIcon.result.mismatch],
    ['failed', TEXTS.accountIcon.result.failed],
  ])('戻り先の photo=%s は文言を出す', async (value, text) => {
    stubApi();
    renderCard(`/settings?photo=${value}`);
    expect((await screen.findByRole('status')).textContent).toBe(text);
  });

  it('設定の画面は、Entra のときだけこの欄を出す', async () => {
    stubApi();
    features.value = { entra: false };
    const { unmount } = renderRoute('/settings', {
      path: '/settings',
      element: <Settings />,
      loaderData: { me },
    });
    await screen.findByRole('group', { name: /外観|表示/ }).catch(() => null);
    expect(screen.queryByRole('heading', { name: TEXTS.accountIcon.title })).toBeNull();
    unmount();

    features.value = { entra: true };
    renderRoute('/settings', { path: '/settings', element: <Settings />, loaderData: { me } });
    const section = await screen.findByRole('region', { name: TEXTS.accountIcon.title });
    expect(
      within(section).getByRole('link', { name: TEXTS.accountIcon.useMicrosoft }),
    ).toBeTruthy();
  });
});
