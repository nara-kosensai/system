// 画面の共通部分の単体試験（戻り先の検査と、失敗の文）。vitest（リポジトリ直下の設定）で動く。
import { describe, expect, it } from 'vitest';
import { ApiError, cleanNext, errorText } from '../assets/lib.js';

const origin = 'https://accounts.example.test';

describe('cleanNext（戻り先の検査）', () => {
  it.each([
    [
      '/api/v1/oauth2/continue?id=5b0c2a2e-8d4f-4f0a-9c55-1e2f3a4b5c6d',
      '/api/v1/oauth2/continue?id=5b0c2a2e-8d4f-4f0a-9c55-1e2f3a4b5c6d',
    ],
    ['/settings', '/settings'],
    ['/settings/security#x', '/settings/security#x'],
  ])('通す: %s', (raw, want) => {
    expect(cleanNext(raw, origin)).toBe(want);
  });

  it.each([
    ['//evil.example'],
    ['/\\evil.example'],
    ['/\t/evil.example'],
    ['/\n/evil.example'],
    ['/ /evil.example'],
    ['https://evil.example/'],
    ['http://accounts.example.test/settings'],
    ['javascript:alert(1)'],
    ['evil.example'],
    ['/'],
    ['/?x=1'],
    [''],
    [null],
    ['/' + 'a'.repeat(2100)],
    ['/a\u0000b'],
  ])('通さない: %j', (raw) => {
    expect(cleanNext(raw, origin)).toBeNull();
  });
});

describe('errorText（失敗の文）', () => {
  it('種類ごとの文', () => {
    expect(errorText(new ApiError(429, 'rate-limited'))).toContain('少し時間');
    expect(errorText(new ApiError(400, 'invalid-code'))).toContain('コードが違います');
  });

  it('画面ごとの上書きを優先する（種類と状態の両方）', () => {
    expect(errorText(new ApiError(401, 'login-failed'), { 'login-failed': '別の文' })).toBe(
      '別の文',
    );
    expect(errorText(new ApiError(401, ''), { 401: '期限' })).toBe('期限');
  });

  it('知らない種類は、英語を見せずに一般の文', () => {
    const t = errorText(new ApiError(500, 'something-odd'));
    expect(t).not.toMatch(/[a-z]{4,}/);
    expect(t).toContain('問題が起きました');
  });

  it('ApiError 以外は一般の文', () => {
    expect(errorText(new Error('boom'))).toContain('問題が起きました');
  });
});
