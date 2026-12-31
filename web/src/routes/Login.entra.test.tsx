// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen } from '@testing-library/react';
import { renderRoute } from '../test/renderRoute';
import { Login } from './Login';
import { TEXTS } from '@/lib/texts';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** Entra ID のとき（features に auth:entra）。FedCM の開始の要求は1つも送らないことも確かめる */
function stubEntra() {
  const fetchMock = vi.fn((url: string) => {
    if (url === '/api/v1/meta')
      return Promise.resolve(json({ version: 'test', features: ['auth:go', 'auth:entra'] }));
    return Promise.resolve(json([]));
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

function renderLogin(path = '/login?next=%2Fvote') {
  return renderRoute(path, { path: '/login', element: <Login />, loaderData: null }, [
    { path: '/vote', element: <p>投票</p> },
  ]);
}

describe('Login（Entra ID）', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('学校の Microsoft アカウントの入口だけを出す（FedCM は使えても試さない・Kosensai ID の説明は出さない）', async () => {
    vi.stubGlobal('IdentityCredential', function IdentityCredential() {});
    const get = vi.fn();
    vi.stubGlobal('navigator', { credentials: { get } });
    const fetchMock = stubEntra();

    renderLogin();

    const link = await screen.findByRole('link', { name: TEXTS.login.entraButton });
    expect(link.getAttribute('href')).toBe('/api/v1/auth/login?next=%2Fvote');
    expect(screen.queryByRole('button', { name: TEXTS.common.login })).toBeNull();
    expect(screen.queryByText(/Kosensai ID/)).toBeNull();
    expect(get).not.toHaveBeenCalled();
    const urls = fetchMock.mock.calls.map((c) => (typeof c[0] === 'string' ? c[0] : ''));
    expect(urls.some((u) => u.startsWith('/api/v1/auth/fedcm/'))).toBe(false);
  });

  it('認証の機関に届かなかったときは、Entra の文言でエラーを出す', async () => {
    stubEntra();
    renderLogin('/login?error=unavailable&next=%2Fvote');
    expect(await screen.findByText(TEXTS.login.entraUnavailable)).toBeTruthy();
    expect(screen.queryByText(/Kosensai ID への接続/)).toBeNull();
  });
});
