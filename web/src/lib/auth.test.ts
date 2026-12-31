import { afterEach, describe, expect, it, vi } from 'vitest';
import { ACCOUNTS_URL, loginHref, safeNext } from './auth';

describe('ログインの入口', () => {
  it('KOS のログインに、今いる path を next として渡す', () => {
    expect(loginHref('/shift?day=2')).toBe('/api/v1/auth/login?next=%2Fshift%3Fday%3D2');
  });

  it('戻り先は KOS の中の path だけ（外へ飛ばさない）', () => {
    expect(safeNext('/home')).toBe('/home');
    expect(safeNext('//evil.example/x')).toBe('/');
    expect(safeNext('https://evil.example')).toBe('/');
    expect(safeNext(null)).toBe('/');
  });

  it('Kosensai ID の既定の URL は本番のもの（VITE_ACCOUNTS_URL で変えられる）', () => {
    expect(ACCOUNTS_URL).toBe('https://accounts.nara-kosensai.com');
  });
});

describe('ログインの機関（features）', () => {
  const metaFetch = (features: string[]) =>
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ version: 'test', features }), {
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.resetModules();
  });

  it('auth:entra があれば entra、なければ Kosensai ID（accounts）', async () => {
    vi.stubGlobal('fetch', metaFetch(['auth:go', 'auth:entra']));
    const entra = await import('./auth');
    expect(await entra.fetchAuthFeatures()).toEqual({ devLogin: false, entra: true });

    vi.resetModules();
    vi.stubGlobal('fetch', metaFetch(['auth:go', 'auth:dev-login']));
    const accounts = await import('./auth');
    expect(await accounts.fetchAuthFeatures()).toEqual({ devLogin: true, entra: false });
  });
});
