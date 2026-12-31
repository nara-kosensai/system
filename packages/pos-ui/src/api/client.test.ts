import { describe, expect, it } from 'vitest';
import { isPublicPath, loginRedirectTarget } from './client';

describe('loginRedirectTarget（401 のときのログインへの送り先）', () => {
  it('ログインしていない staff の画面の 401 は、今の画面を戻り先にして店舗側のログインの画面（/login）へ送る', () => {
    expect(loginRedirectTarget(401, null, '/shops/abc/kitchen', '?tab=all', false)).toBe(
      '/login?next=' + encodeURIComponent('/shops/abc/kitchen?tab=all'),
    );
  });

  it('WWW-Authenticate が StepUp なら、ログインし直さず再認証へ送る（21-FR-92）', () => {
    expect(loginRedirectTarget(401, 'StepUp acr=aal2', '/staff', '', false)).toBe(
      '/api/v1/auth/reauth?acr=aal2&next=' + encodeURIComponent('/staff'),
    );
  });

  it('共用端末の登録（/device）では 401 でもログインへ送らない（端末は Kosensai ID のログインを持たない）', () => {
    expect(loginRedirectTarget(401, null, '/device', '', false)).toBeNull();
    expect(loginRedirectTarget(401, null, '/device/x', '', false)).toBeNull();
  });

  it('ログインの画面（/login）自体の 401 では送らない（ループしない）', () => {
    expect(loginRedirectTarget(401, null, '/login', '?next=%2Fshops', false)).toBeNull();
  });

  it('来場者の画面（/m/）では送らない', () => {
    expect(loginRedirectTarget(401, null, '/m/orders', '', false)).toBeNull();
  });

  it('端末の Cookie で動いている画面では送らない', () => {
    expect(loginRedirectTarget(401, null, '/shops/abc/kitchen', '', true)).toBeNull();
  });

  it('401 以外では送らない', () => {
    expect(loginRedirectTarget(404, null, '/shops/abc', '', false)).toBeNull();
    expect(loginRedirectTarget(200, null, '/shops/abc', '', false)).toBeNull();
  });
});

describe('isPublicPath', () => {
  it('/login・/device・/m/ は公開、店舗の画面は公開でない', () => {
    expect(isPublicPath('/device')).toBe(true);
    expect(isPublicPath('/login')).toBe(true);
    expect(isPublicPath('/loginx')).toBe(false);
    expect(isPublicPath('/m/dev-shop')).toBe(true);
    expect(isPublicPath('/device-list')).toBe(false);
    expect(isPublicPath('/shops/abc')).toBe(false);
  });
});
