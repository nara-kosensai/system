// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { LoginPage } from './LoginPage';
import { installFetch, json, problem } from '../test/fakes';
import { TEXTS } from '../lib/texts';

const sso = vi.hoisted(() => ({ requestFedCMCode: vi.fn(), takeSignedOut: vi.fn(() => false) }));
vi.mock('@kosensai/sso', () => sso);

const start = {
  config_url: 'https://accounts.example.test/fedcm/config.json',
  client_id: 'pos',
  nonce: 'n-1',
  params: { request_uri: 'urn:ietf:params:oauth:request_uri:abc' },
};

/** 画面の移動（location.assign）を覚える。リダイレクトのログインへの移動は、ここに届く */
function stubLocation() {
  const assign = vi.fn();
  // origin は API の URL に使うので残す
  vi.stubGlobal('location', { origin: window.location.origin, assign });
  return assign;
}

/** ログインの画面を、戻り先の画面（/shops/x）と一緒に開く */
function renderAt(path = '/login?next=%2Fshops%2Fx') {
  const router = createMemoryRouter(
    [
      { path: '/login', element: <LoginPage /> },
      { path: '/shops/:id', element: <p>店の画面</p> },
    ],
    { initialEntries: [path] },
  );
  render(<RouterProvider router={router} />);
  return router;
}

/** FedCM が使えるブラウザ（IdentityCredential がある）にするか */
function fedcmBrowser(on: boolean) {
  if (on)
    (globalThis as { IdentityCredential?: unknown }).IdentityCredential =
      function IdentityCredential() {};
  else delete (globalThis as { IdentityCredential?: unknown }).IdentityCredential;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  sso.requestFedCMCode.mockReset();
  fedcmBrowser(false);
});

describe('店舗側のログインの画面（LoginPage）', () => {
  it('開いたら FedCM を静かに1回（passive）。閉じたら何も出さず、ログインのボタンを残す', async () => {
    fedcmBrowser(true);
    sso.requestFedCMCode.mockResolvedValueOnce(undefined);
    const f = installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
    ]);
    renderAt();

    await waitFor(() => expect(sso.requestFedCMCode).toHaveBeenCalledTimes(1));
    expect(sso.requestFedCMCode.mock.calls[0]?.[0]).toMatchObject({
      clientId: 'pos',
      nonce: 'n-1',
      mode: 'passive',
    });
    expect(f.calls[0]?.url).toBe('/api/v1/auth/fedcm/start?next=%2Fshops%2Fx');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByRole('button', { name: TEXTS.login.submit })).toBeEnabled();
    expect(screen.queryByRole('link', { name: '別の画面でログイン' })).toBeNull();
  });

  it('ログアウトの直後は、開いても FedCM を自動で試さない（同じアカウントで戻らない）', async () => {
    fedcmBrowser(true);
    sso.takeSignedOut.mockReturnValueOnce(true);
    installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
    ]);
    renderAt();

    expect(await screen.findByRole('button', { name: TEXTS.login.submit })).toBeEnabled();
    expect(sso.requestFedCMCode).not.toHaveBeenCalled();
  });

  it('開いたときに成功したら、戻り先へ移る（ボタンは要らない）', async () => {
    fedcmBrowser(true);
    sso.requestFedCMCode.mockResolvedValueOnce('code-1');
    installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
      {
        method: 'POST',
        path: /^\/api\/v1\/auth\/fedcm\/complete$/,
        respond: () => json({ next: '/shops/x' }),
      },
    ]);
    const router = renderAt();
    await waitFor(() => expect(router.state.location.pathname).toBe('/shops/x'));
  });

  it('ボタンでは button モード。成功したら認可コードを完了に送って戻り先へ移る', async () => {
    fedcmBrowser(true);
    sso.requestFedCMCode.mockResolvedValueOnce(undefined).mockResolvedValueOnce('code-2');
    const f = installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
      {
        method: 'POST',
        path: /^\/api\/v1\/auth\/fedcm\/complete$/,
        respond: () => json({ next: '/shops/x' }),
      },
    ]);
    const router = renderAt();
    await waitFor(() => expect(sso.requestFedCMCode).toHaveBeenCalledTimes(1));

    await userEvent.click(screen.getByRole('button', { name: TEXTS.login.submit }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/shops/x'));
    expect(sso.requestFedCMCode.mock.calls[1]?.[0]).toMatchObject({ mode: 'button' });
    const complete = f.calls.find((c) => c.url === '/api/v1/auth/fedcm/complete');
    expect(complete?.body).toEqual({ code: 'code-2' });
  });

  it('押して閉じたら、リダイレクトのログインへ移る（別の入口のボタンは出さない）', async () => {
    fedcmBrowser(true);
    sso.requestFedCMCode.mockResolvedValueOnce(undefined).mockResolvedValueOnce(undefined);
    installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
    ]);
    const assign = stubLocation();
    renderAt();
    await waitFor(() => expect(sso.requestFedCMCode).toHaveBeenCalledTimes(1));

    await userEvent.click(screen.getByRole('button', { name: TEXTS.login.submit }));
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('/api/v1/auth/login?next=%2Fshops%2Fx'),
    );
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('失敗（サーバーが断った）は、画面に理由を短く出し、もう一度押せる', async () => {
    fedcmBrowser(true);
    sso.requestFedCMCode.mockResolvedValueOnce(undefined).mockResolvedValueOnce('code-3');
    installFetch([
      { method: 'POST', path: /^\/api\/v1\/auth\/fedcm\/start$/, respond: () => json(start) },
      {
        method: 'POST',
        path: /^\/api\/v1\/auth\/fedcm\/complete$/,
        respond: () => json({ error: 'expired' }, 401),
      },
    ]);
    renderAt();
    await waitFor(() => expect(sso.requestFedCMCode).toHaveBeenCalledTimes(1));

    const assign = stubLocation();
    await userEvent.click(screen.getByRole('button', { name: TEXTS.login.submit }));
    expect(await screen.findByRole('alert')).toHaveTextContent(TEXTS.login.failed);
    expect(assign).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: TEXTS.login.submit })).toBeEnabled();
  });

  it('開始が通らなければ（Kosensai ID に届かない）、リダイレクトのログインへ移る', async () => {
    fedcmBrowser(true);
    installFetch([
      {
        method: 'POST',
        path: /^\/api\/v1\/auth\/fedcm\/start$/,
        respond: () => problem(503, 'identity-unavailable'),
      },
    ]);
    const assign = stubLocation();
    renderAt();
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.login.submit }));
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('/api/v1/auth/login?next=%2Fshops%2Fx'),
    );
    expect(sso.requestFedCMCode).not.toHaveBeenCalled();
  });

  it('サーバーに FedCM の入口がない（404。Entra ID のとき）なら、開いても何も出さず、ボタンからリダイレクトのログインへ移る', async () => {
    fedcmBrowser(true);
    const f = installFetch([
      {
        method: 'POST',
        path: /^\/api\/v1\/auth\/fedcm\/start$/,
        respond: () => problem(404, 'not-found'),
      },
    ]);
    const assign = stubLocation();
    renderAt();
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.login.submit }));
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('/api/v1/auth/login?next=%2Fshops%2Fx'),
    );
    expect(sso.requestFedCMCode).not.toHaveBeenCalled();
    expect(f.calls.every((c) => c.url === '/api/v1/auth/fedcm/start?next=%2Fshops%2Fx')).toBe(true);
  });

  it('FedCM が使えないブラウザでは、FedCM を呼ばず、リダイレクトの入口だけを出す', () => {
    fedcmBrowser(false);
    const f = installFetch([]);
    renderAt();
    const link = screen.getByRole('link', { name: TEXTS.login.submit });
    expect(link).toHaveAttribute('href', '/api/v1/auth/login?next=%2Fshops%2Fx');
    expect(screen.queryByRole('button', { name: TEXTS.login.submit })).toBeNull();
    expect(sso.requestFedCMCode).not.toHaveBeenCalled();
    expect(f.calls).toHaveLength(0);
  });
});
