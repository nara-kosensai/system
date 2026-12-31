import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  codeChallenge,
  markSignedOut,
  takeSignedOut,
  completeSignIn,
  randomVerifier,
  requestFedCMCode,
  setLoginStatus,
  signIn,
  SignInError,
  type AuthorizationCodeResult,
} from './index';

const CONFIG_URL = 'https://accounts.example.test/fedcm/config.json';
const REDIRECT = 'https://rp.example.test/cb';
const CLIENT = 'rp-demo';

function memoryStorage(): Storage {
  const m = new Map<string, string>();
  return {
    get length() {
      return m.size;
    },
    clear: () => m.clear(),
    getItem: (k: string) => m.get(k) ?? null,
    key: (i: number) => [...m.keys()][i] ?? null,
    removeItem: (k: string) => void m.delete(k),
    setItem: (k: string, v: string) => void m.set(k, String(v)),
  };
}

let location: { href: string; pathname: string; assign: ReturnType<typeof vi.fn> };
let storage: Storage;

beforeEach(() => {
  storage = memoryStorage();
  location = { href: 'https://rp.example.test/start', pathname: '/cb', assign: vi.fn() };
  vi.stubGlobal('location', location);
  vi.stubGlobal('sessionStorage', storage);
  vi.stubGlobal('history', { replaceState: vi.fn() });
  vi.stubGlobal('navigator', {});
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function stubFedCM(get: (options: unknown) => unknown): ReturnType<typeof vi.fn> {
  const fn = vi.fn(get);
  vi.stubGlobal('IdentityCredential', function IdentityCredential() {});
  vi.stubGlobal('navigator', { credentials: { get: fn } });
  return fn;
}

function pendingVerifier(): string {
  const raw = storage.getItem('kosensai-sso:pending');
  if (!raw) throw new Error('no pending request');
  return (JSON.parse(raw) as { codeVerifier: string }).codeVerifier;
}

describe('PKCE helpers', () => {
  it('matches the RFC 7636 appendix B vector', async () => {
    expect(await codeChallenge('dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk')).toBe(
      'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM',
    );
  });

  it('makes verifiers of 64 unreserved characters', () => {
    const v = randomVerifier();
    expect(v).toHaveLength(64);
    expect(v).toMatch(/^[A-Za-z0-9_-]+$/);
    expect(randomVerifier()).not.toBe(v);
  });
});

describe('signIn with FedCM', () => {
  it('asks the IdP in button mode with the PKCE challenge and hands the code to onCode', async () => {
    const get = stubFedCM(() => Promise.resolve({ token: 'CODE-1' }));
    const onCode = vi.fn();
    await signIn({ configURL: CONFIG_URL, clientId: CLIENT, redirectUri: REDIRECT, onCode });

    expect(get).toHaveBeenCalledTimes(1);
    const req = get.mock.calls[0]?.[0] as {
      identity: { mode: string; providers: Array<Record<string, unknown>> };
    };
    expect(req.identity.mode).toBe('button');
    const p = req.identity.providers[0] as {
      configURL: string;
      clientId: string;
      nonce: string;
      params: Record<string, string>;
    };
    expect(p.configURL).toBe(CONFIG_URL);
    expect(p.clientId).toBe(CLIENT);
    expect(p.params.code_challenge_method).toBe('S256');
    expect(p.params.redirect_uri).toBe(REDIRECT);
    expect(p.params.scope).toBe('openid profile email');

    const result = onCode.mock.calls[0]?.[0] as AuthorizationCodeResult;
    expect(result.via).toBe('fedcm');
    expect(result.code).toBe('CODE-1');
    expect(result.nonce).toBe(p.nonce);
    expect(p.params.code_challenge).toBe(await codeChallenge(result.codeVerifier));
    expect(location.assign).not.toHaveBeenCalled();
  });

  it('retries without the mode when the browser rejects it as unsupported', async () => {
    const get = stubFedCM((options) => {
      if ((options as { identity: { mode?: string } }).identity.mode)
        throw new TypeError('unsupported mode');
      return { token: 'CODE-2' };
    });
    const onCode = vi.fn();
    await signIn({ configURL: CONFIG_URL, clientId: CLIENT, redirectUri: REDIRECT, onCode });
    expect(get).toHaveBeenCalledTimes(2);
    expect((onCode.mock.calls[0]?.[0] as AuthorizationCodeResult).code).toBe('CODE-2');
  });

  it('falls back to the PKCE redirect when the user declines or FedCM fails', async () => {
    const get = stubFedCM(() => {
      throw new DOMException('not allowed', 'NotAllowedError');
    });
    const onCode = vi.fn();
    await signIn({
      configURL: CONFIG_URL,
      clientId: CLIENT,
      redirectUri: REDIRECT,
      scope: 'openid email',
      onCode,
    });
    expect(get).toHaveBeenCalledTimes(1);
    expect(onCode).not.toHaveBeenCalled();
    expect(location.assign).toHaveBeenCalledTimes(1);
    const url = new URL(location.assign.mock.calls[0]?.[0] as string);
    expect(url.origin + url.pathname).toBe('https://accounts.example.test/oauth2/authorize');
    expect(url.searchParams.get('response_type')).toBe('code');
    expect(url.searchParams.get('client_id')).toBe(CLIENT);
    expect(url.searchParams.get('redirect_uri')).toBe(REDIRECT);
    expect(url.searchParams.get('scope')).toBe('openid email');
    expect(url.searchParams.get('code_challenge_method')).toBe('S256');
    expect(url.searchParams.get('code_challenge')).toBe(await codeChallenge(pendingVerifier()));
    expect(url.searchParams.get('state')).toBeTruthy();
  });
});

describe('signIn without FedCM', () => {
  it('uses the PKCE redirect when IdentityCredential is missing', async () => {
    const onCode = vi.fn();
    await signIn({ configURL: CONFIG_URL, clientId: CLIENT, redirectUri: REDIRECT, onCode });
    expect(location.assign).toHaveBeenCalledTimes(1);
    expect(onCode).not.toHaveBeenCalled();
  });
});

describe('completeSignIn', () => {
  async function startRedirect(): Promise<{ state: string; verifier: string }> {
    await signIn({
      configURL: CONFIG_URL,
      clientId: CLIENT,
      redirectUri: REDIRECT,
      onCode: vi.fn(),
    });
    const url = new URL(location.assign.mock.calls[0]?.[0] as string);
    return { state: url.searchParams.get('state') ?? '', verifier: pendingVerifier() };
  }

  it('hands the code and the verifier to onCode on the way back', async () => {
    const { state, verifier } = await startRedirect();
    location.href = `${REDIRECT}?code=AUTH&state=${state}&iss=${encodeURIComponent('https://accounts.example.test')}`;
    const onCode = vi.fn();
    expect(await completeSignIn(onCode)).toBe(true);
    expect(onCode).toHaveBeenCalledWith(
      expect.objectContaining({
        code: 'AUTH',
        codeVerifier: verifier,
        redirectUri: REDIRECT,
        clientId: CLIENT,
        via: 'redirect',
      }),
    );
    expect(storage.getItem('kosensai-sso:pending')).toBeNull();
  });

  it('rejects a state that does not match', async () => {
    await startRedirect();
    location.href = `${REDIRECT}?code=AUTH&state=other`;
    await expect(completeSignIn(vi.fn())).rejects.toMatchObject({ reason: 'state-mismatch' });
  });

  it('rejects an issuer that does not match', async () => {
    const { state } = await startRedirect();
    location.href = `${REDIRECT}?code=AUTH&state=${state}&iss=${encodeURIComponent('https://evil.example.test')}`;
    await expect(completeSignIn(vi.fn())).rejects.toMatchObject({ reason: 'issuer-mismatch' });
  });

  it('reports a denied sign-in and a missing pending request', async () => {
    const { state } = await startRedirect();
    location.href = `${REDIRECT}?error=access_denied&state=${state}`;
    await expect(completeSignIn(vi.fn())).rejects.toBeInstanceOf(SignInError);
    location.href = REDIRECT;
    await expect(completeSignIn(vi.fn())).resolves.toBe(false);

    location.href = `${REDIRECT}?code=AUTH&state=${state}`;
    await expect(completeSignIn(vi.fn())).rejects.toMatchObject({ reason: 'no-pending-request' });
  });

  it('does nothing when the page is not a callback', async () => {
    expect(await completeSignIn(vi.fn())).toBe(false);
  });
});

describe('setLoginStatus', () => {
  it('calls navigator.login.setStatus when the browser has it', async () => {
    const setStatus = vi.fn(() => Promise.resolve(undefined));
    vi.stubGlobal('navigator', { login: { setStatus } });
    await setLoginStatus('logged-in');
    expect(setStatus).toHaveBeenCalledWith('logged-in');
  });

  it('does nothing without the Login Status API', async () => {
    await expect(setLoginStatus('logged-out')).resolves.toBeUndefined();
  });
});

describe('requestFedCMCode（サーバーが作った nonce と params で FedCM を頼む）', () => {
  const req = {
    configURL: CONFIG_URL,
    clientId: CLIENT,
    nonce: 'nonce-from-server',
    params: { request_uri: 'urn:ietf:params:oauth:request_uri:abc' },
  };

  it('FedCM のトークン（認可コード）を返し、サーバーの nonce と params をそのまま渡す', async () => {
    const get = stubFedCM(() => Promise.resolve({ token: 'code-1' }));
    await expect(requestFedCMCode({ ...req, mode: 'button' })).resolves.toBe('code-1');
    const opts = get.mock.calls[0]?.[0] as {
      identity: { providers: Array<Record<string, unknown>>; mode?: string };
    };
    expect(opts.identity.mode).toBe('button');
    expect(opts.identity.providers[0]).toEqual({ ...req, mode: undefined, params: req.params });
  });

  it('IdentityCredential がなければ undefined（FedCM を呼ばない）', async () => {
    await expect(requestFedCMCode(req)).resolves.toBeUndefined();
  });

  it('利用者が閉じた・拒んだ・失敗したときは undefined（例外を投げない）', async () => {
    stubFedCM(() => Promise.reject(new DOMException('closed', 'NotAllowedError')));
    await expect(requestFedCMCode(req)).resolves.toBeUndefined();
  });

  it('mode を知らないブラウザ（TypeError）は、mode なしで頼み直す', async () => {
    let calls = 0;
    const get = stubFedCM((options) => {
      calls++;
      const identity = (options as { identity: { mode?: string } }).identity;
      if (identity.mode) return Promise.reject(new TypeError('unknown mode'));
      return Promise.resolve({ token: 'code-2' });
    });
    await expect(requestFedCMCode({ ...req, mode: 'button' })).resolves.toBe('code-2');
    expect(calls).toBe(2);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it('トークンが文字列でなければ undefined', async () => {
    stubFedCM(() => Promise.resolve({ token: 42 }));
    await expect(requestFedCMCode(req)).resolves.toBeUndefined();
  });
});

describe('markSignedOut / takeSignedOut', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('ログアウトで自動の再認証を止め、印は1回だけ読める', async () => {
    const preventSilentAccess = vi.fn(() => Promise.resolve());
    vi.stubGlobal('sessionStorage', memoryStorage());
    vi.stubGlobal('navigator', { credentials: { preventSilentAccess } });
    expect(takeSignedOut()).toBe(false);
    await markSignedOut();
    expect(preventSilentAccess).toHaveBeenCalledTimes(1);
    expect(takeSignedOut()).toBe(true);
    expect(takeSignedOut()).toBe(false);
  });

  it('Credential Management API がなくても、ログアウトを止めない', async () => {
    vi.stubGlobal('sessionStorage', memoryStorage());
    vi.stubGlobal('navigator', {});
    await expect(markSignedOut()).resolves.toBeUndefined();
    expect(takeSignedOut()).toBe(true);
  });
});
