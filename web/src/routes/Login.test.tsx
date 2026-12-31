// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderRoute } from '../test/renderRoute';
import { Login } from './Login';
import { TEXTS } from '@/lib/texts';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** 通信は空の応答にする（ログインの入口は、利用の機能の答えだけで決まる） */
function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url === '/api/v1/meta')
        return Promise.resolve(json({ version: 'test', features: ['auth:go'] }));
      return Promise.resolve(json([]));
    }),
  );
}

describe('Login', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('通常のログインの入口を出す（2つ目の確認は任意なので、ログインの入口を止めない）', async () => {
    stubFetch();
    renderRoute('/login', { path: '/login', element: <Login />, loaderData: null });

    expect(await screen.findByRole('link', { name: TEXTS.common.login })).toBeTruthy();
    expect(screen.queryByText(/2つ目の確認/)).toBeNull();
  });
});

const FEDCM_START = {
  config_url: 'https://accounts.example.test/fedcm/config.json',
  client_id: 'hr-system',
  nonce: 'nonce-1',
  params: { request_uri: 'urn:ietf:params:oauth:request_uri:r1' },
};

/** FedCM の試験の通信: 開始と完了の応答を返し、呼ばれた完了の本文を覚える */
function stubFedCMFlow(opts: { completeNext?: string; completeStatus?: number } = {}) {
  const complete = vi.fn();
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url === '/api/v1/meta')
        return Promise.resolve(json({ version: 'test', features: ['auth:go'] }));
      if (url.startsWith('/api/v1/auth/fedcm/start')) return Promise.resolve(json(FEDCM_START));
      if (url === '/api/v1/auth/fedcm/complete') {
        complete(JSON.parse(typeof init?.body === 'string' ? init.body : '{}'));
        return Promise.resolve(
          opts.completeStatus && opts.completeStatus !== 200
            ? json({ error: 'not-invited' }, opts.completeStatus)
            : json({ next: opts.completeNext ?? '/' }),
        );
      }
      return Promise.resolve(json([]));
    }),
  );
  return { complete };
}

/** 画面の移動（location.assign）を覚える。リダイレクトのログインへの移動は、ここに届く */
function stubLocation() {
  const assign = vi.fn();
  vi.stubGlobal('location', { assign });
  return assign;
}

/** FedCM の IdentityCredential を置く。mode ごとの応答を決める（passive は既定で閉じられた扱い） */
function stubIdentityCredential(byMode: (mode: string | undefined) => Promise<unknown>) {
  const get = vi.fn((options: { identity: { mode?: string } }) => byMode(options.identity.mode));
  vi.stubGlobal('IdentityCredential', function IdentityCredential() {});
  vi.stubGlobal('navigator', { credentials: { get } });
  return get;
}

const dismissed = () => Promise.reject(new DOMException('closed', 'NotAllowedError'));

function renderLogin(path = '/login?next=%2Fvote') {
  return renderRoute(path, { path: '/login', element: <Login />, loaderData: null }, [
    { path: '/', element: <p>ホーム</p> },
    { path: '/vote', element: <p>投票</p> },
  ]);
}

describe('Login（FedCM）', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('FedCM が使えないブラウザでは、従来のリダイレクトの入口だけを出す（FedCM の要求は送らない）', async () => {
    const { complete } = stubFedCMFlow();
    renderLogin();
    const link = await screen.findByRole('link', { name: TEXTS.common.login });
    expect(link.getAttribute('href')).toBe('/api/v1/auth/login?next=%2Fvote');
    expect(screen.queryByRole('button', { name: TEXTS.common.login })).toBeNull();
    expect(complete).not.toHaveBeenCalled();
    expect(
      vi.mocked(fetch).mock.calls.map((c) => (typeof c[0] === 'string' ? c[0] : '')),
    ).not.toContain('/api/v1/auth/fedcm/start?next=%2Fvote');
  });

  it('ボタンで FedCM にログインでき、成功したら next へ移る（mode は button）', async () => {
    const { complete } = stubFedCMFlow({ completeNext: '/vote' });
    const get = stubIdentityCredential((mode) =>
      mode === 'button' ? Promise.resolve({ token: 'code-1' }) : dismissed(),
    );
    renderLogin();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.login }));
    expect(await screen.findByText('投票')).toBeTruthy();
    expect(complete).toHaveBeenCalledWith({ code: 'code-1' });
    expect(get.mock.calls.some((c) => c[0].identity.mode === 'button')).toBe(true);
  });

  it('FedCM のボタンは1つだけ（別の画面でログインの入口は出さない）', async () => {
    stubFedCMFlow();
    stubIdentityCredential(() => dismissed());
    renderLogin();
    await screen.findByRole('button', { name: TEXTS.common.login });
    expect(screen.queryByRole('link', { name: '別の画面でログイン' })).toBeNull();
    expect(screen.queryByRole('link', { name: TEXTS.common.login })).toBeNull();
  });

  it('利用者が閉じたら、何も出さず、別の画面（リダイレクト）のログインへ移る', async () => {
    const { complete } = stubFedCMFlow();
    stubIdentityCredential(() => dismissed());
    const assign = stubLocation();
    renderLogin();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.login }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/api/v1/auth/login?next=%2Fvote'));
    expect(complete).not.toHaveBeenCalled();
    expect(screen.queryByText(/ログインに失敗/)).toBeNull();
  });

  it('FedCM の開始が通らなければ（コードを得る前の失敗）、別の画面のログインへ移る', async () => {
    const complete = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url === '/api/v1/meta')
          return Promise.resolve(json({ version: 'test', features: ['auth:go'] }));
        if (url.startsWith('/api/v1/auth/fedcm/start')) return Promise.resolve(json({}, 503));
        if (url === '/api/v1/auth/fedcm/complete') complete();
        return Promise.resolve(json([]));
      }),
    );
    const get = stubIdentityCredential(() => Promise.resolve({ token: 'x' }));
    const assign = stubLocation();
    renderLogin();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.login }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/api/v1/auth/login?next=%2Fvote'));
    expect(get).toHaveBeenCalledTimes(0);
    expect(complete).not.toHaveBeenCalled();
  });

  it('ページを開いたとき、自動の再ログイン（passive）が成功したら next へ移る', async () => {
    stubFedCMFlow({ completeNext: '/vote' });
    const get = stubIdentityCredential((mode) =>
      mode === 'passive' ? Promise.resolve({ token: 'code-p' }) : dismissed(),
    );
    renderLogin();
    expect(await screen.findByText('投票')).toBeTruthy();
    expect(get.mock.calls[0]?.[0].identity.mode).toBe('passive');
  });

  it('自動の再ログインは、エラーつきのログインの画面では試さない（戻りのループを防ぐ）', async () => {
    stubFedCMFlow();
    const get = stubIdentityCredential(() => Promise.resolve({ token: 'code-x' }));
    renderLogin('/login?error=not-invited&next=%2Fvote');
    await screen.findByText(TEXTS.login.notInvited);
    expect(get).not.toHaveBeenCalled();
  });

  it('ログアウトの直後は、自動の再ログインを試さない（同じアカウントですぐ戻らない）', async () => {
    stubFedCMFlow({ completeNext: '/vote' });
    const get = stubIdentityCredential(() => Promise.resolve({ token: 'code-p' }));
    sessionStorage.setItem('kosensai-sso:signed-out', '1');
    renderLogin();
    expect(await screen.findByRole('button', { name: TEXTS.common.login })).toBeTruthy();
    // 印は1回で消える（消すのはボタンの描画の後の処理なので、待つ）
    await waitFor(() => expect(sessionStorage.getItem('kosensai-sso:signed-out')).toBeNull());
    expect(get).not.toHaveBeenCalled();
  });

  it('完了が失敗したら、その理由をログインの画面に出す（招待されていない人など）', async () => {
    stubFedCMFlow({ completeStatus: 401 });
    stubIdentityCredential((mode) =>
      mode === 'button' ? Promise.resolve({ token: 'code-bad' }) : dismissed(),
    );
    const assign = stubLocation();
    renderLogin();
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.login }));
    expect(await screen.findByText(TEXTS.login.notInvited)).toBeTruthy();
    // code は得ているので、リダイレクトへは送らない（ボタンでもう一度押せる）
    expect(assign).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: TEXTS.common.login })).toBeEnabled();
  });
});
