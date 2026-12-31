import { describe, expect, it } from 'vitest';
import { loginHref, loginPageHref, reauthHref, safeNext } from './nextPath';

describe('safeNext（ログイン後の戻り先）', () => {
  it('POS の中の path はそのまま通す', () => {
    expect(safeNext('/shops/abc/kitchen?tab=1')).toBe('/shops/abc/kitchen?tab=1');
  });

  it('外のサイト・プロトコル相対・バックスラッシュ・全角のスラッシュは既定へ戻す', () => {
    for (const bad of [
      'https://evil.example/',
      '//evil.example',
      '/\\evil.example',
      '／／evil.example',
      'javascript:alert(1)',
      '/a\nb',
      '',
    ]) {
      expect(safeNext(bad)).toBe('/');
    }
    expect(safeNext(null, '/staff')).toBe('/staff');
  });

  it('loginPageHref は店舗側のログインの画面へ、戻り先を整えて送る', () => {
    expect(loginPageHref('//evil.example')).toBe('/login?next=%2F');
    expect(loginPageHref('/shops/1')).toBe('/login?next=%2Fshops%2F1');
  });

  it('loginHref は戻り先を整えてから URL にする', () => {
    expect(loginHref('//evil.example')).toBe('/api/v1/auth/login?next=%2F');
    expect(loginHref('/shops/1')).toBe('/api/v1/auth/login?next=%2Fshops%2F1');
  });

  it('reauthHref は aal2 の再認証へ、戻り先を整えて送る（21-FR-92）', () => {
    expect(reauthHref('//evil.example')).toBe('/api/v1/auth/reauth?acr=aal2&next=%2F');
    expect(reauthHref('/shops/1/orders')).toBe(
      '/api/v1/auth/reauth?acr=aal2&next=%2Fshops%2F1%2Forders',
    );
  });
});
