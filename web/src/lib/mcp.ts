/**
 * AI アプリ（MCP）の接続（SPEC-24）の API と、許可の画面の要求の読み取り。
 * 許可は管理者だけ。許可の画面は、AI アプリの認可の要求（クエリ）を受けて、人が決めたときだけ送る。
 */
import type { components } from '@/lib/api/schema';
import { v1 } from '@/lib/auth';
import { TEXTS } from './texts';

const T = TEXTS.mcp;

export type McpAuthorizationRequest = components['schemas']['McpAuthorizationRequest'];
export type McpAuthorization = components['schemas']['McpAuthorization'];
export type McpConnection = components['schemas']['McpConnection'];
export type McpConnections = components['schemas']['McpConnections'];

export const mcpApi = {
  connections: () => v1<McpConnections>('/mcp/connections'),
  authorize: (body: McpAuthorizationRequest) =>
    v1<McpAuthorization>('/mcp/connections', 'POST', body),
  revoke: (id: string) => v1<void>(`/mcp/connections/${encodeURIComponent(id)}`, 'DELETE'),
};

/** 戻り先の URL のホスト。URL として読めないときは null */
export function redirectHostOf(raw: string): string | null {
  try {
    const host = new URL(raw).hostname;
    return host === '' ? null : host;
  } catch {
    return null;
  }
}

/** 戻り先がこの端末のアプリ（ループバック）か */
export const isLocalHost = (host: string): boolean => host === 'localhost' || host === '127.0.0.1';

/** 画面に出すつなぐ先の名前（ループバックは「この端末のアプリ」と分かる文にする） */
export function appLabelOf(host: string): string {
  return isLocalHost(host) ? T.localAppLabel : host;
}

/**
 * 許可の画面のクエリから、許可の要求を作る。必須が足りない・戻り先が URL として読めないときは null。
 * state と resource は、ないときは送らない。
 */
export function authorizeRequestOf(params: URLSearchParams): McpAuthorizationRequest | null {
  const get = (key: string): string | undefined => params.get(key) || undefined;
  const responseType = get('response_type');
  const clientId = get('client_id');
  const redirectUri = get('redirect_uri');
  const codeChallenge = get('code_challenge');
  const codeChallengeMethod = get('code_challenge_method');
  if (!responseType || !clientId || !redirectUri || !codeChallenge || !codeChallengeMethod)
    return null;
  if (redirectHostOf(redirectUri) === null) return null;
  const req: McpAuthorizationRequest = {
    responseType,
    clientId,
    redirectUri,
    codeChallenge,
    codeChallengeMethod,
  };
  const state = get('state');
  if (state !== undefined) req.state = state;
  const resource = get('resource');
  if (resource !== undefined) req.resource = resource;
  return req;
}
