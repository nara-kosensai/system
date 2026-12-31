import { describe, expect, it } from 'vitest';
import { appLabelOf, authorizeRequestOf, redirectHostOf } from './mcp';

const base =
  'response_type=code&client_id=abc&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fcallback' +
  '&code_challenge=xyz&code_challenge_method=S256';

describe('許可の要求', () => {
  it('必須のクエリから、camelCase の要求を作る。state と resource がなければ送らない', () => {
    expect(authorizeRequestOf(new URLSearchParams(base))).toEqual({
      responseType: 'code',
      clientId: 'abc',
      redirectUri: 'https://claude.ai/api/mcp/callback',
      codeChallenge: 'xyz',
      codeChallengeMethod: 'S256',
    });
  });

  it('state と resource があれば、そのまま送る', () => {
    const req = authorizeRequestOf(new URLSearchParams(`${base}&state=s1&resource=r1`));
    expect(req?.state).toBe('s1');
    expect(req?.resource).toBe('r1');
  });

  it('空の state は、ないものとして省く', () => {
    expect(authorizeRequestOf(new URLSearchParams(`${base}&state=`))).not.toHaveProperty('state');
  });

  it.each([
    'response_type',
    'client_id',
    'redirect_uri',
    'code_challenge',
    'code_challenge_method',
  ])('%s が足りなければ、要求を作らない', (key) => {
    const params = new URLSearchParams(base);
    params.delete(key);
    expect(authorizeRequestOf(params)).toBeNull();
  });

  it('戻り先が URL として読めなければ、要求を作らない', () => {
    const params = new URLSearchParams(base);
    params.set('redirect_uri', 'not a url');
    expect(authorizeRequestOf(params)).toBeNull();
  });
});

describe('戻り先のホスト', () => {
  it('ホストを取る。読めないもの・ホストのないものは null', () => {
    expect(redirectHostOf('https://claude.ai/api/mcp/callback')).toBe('claude.ai');
    expect(redirectHostOf('http://localhost:8080/callback')).toBe('localhost');
    expect(redirectHostOf('javascript:alert(1)')).toBeNull();
    expect(redirectHostOf('ふつうの文')).toBeNull();
  });

  it('この端末のアプリ（localhost・127.0.0.1）は、名前を分かる文にする', () => {
    expect(appLabelOf('localhost')).toBe('この端末のアプリ（localhost）');
    expect(appLabelOf('127.0.0.1')).toBe('この端末のアプリ（localhost）');
    expect(appLabelOf('claude.ai')).toBe('claude.ai');
  });
});
