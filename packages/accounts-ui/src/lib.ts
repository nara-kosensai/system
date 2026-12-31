// Kosensai ID の画面の共通部分（API・戻り先の検査・パスキー）。
// テスト（services/accounts/internal/webui/test/lib.test.js）が Node で読むため、
// モジュールの読み込み時に window / document へ触れず、React などへも依存しない。

const JSON_TYPE = 'application/json';

/** API の失敗。problem は RFC 9457 の type の末尾（rate-limited など）。通信の失敗は status 0 */
export class ApiError extends Error {
  status: number;
  problem: string;

  constructor(status: number, problem?: string) {
    super(problem || `http-${status}`);
    this.status = status;
    this.problem = problem || '';
  }
}

export interface ApiOptions {
  method?: string;
  body?: unknown;
}

export interface ApiResult<T = unknown> {
  status: number;
  data: T;
}

/** /api/v1 を呼ぶ。成功なら { status, data }（本文がなければ data は undefined） */
export async function api<T = unknown>(
  path: string,
  { method = 'GET', body }: ApiOptions = {},
): Promise<ApiResult<T>> {
  const headers: Record<string, string> = { Accept: JSON_TYPE };
  const init: RequestInit = {
    method,
    credentials: 'same-origin',
    cache: 'no-store',
    headers,
  };
  if (body !== undefined) {
    headers['Content-Type'] = JSON_TYPE;
    init.body = JSON.stringify(body);
  }
  let res: Response;
  try {
    res = await fetch(`/api/v1${path}`, init);
  } catch {
    throw new ApiError(0, 'network');
  }
  const text = await res.text();
  let data: unknown;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = undefined;
    }
  }
  if (!res.ok) {
    const problemType =
      data &&
      typeof data === 'object' &&
      'type' in data &&
      typeof (data as { type?: unknown }).type === 'string'
        ? ((data as { type: string }).type.split('/').pop() ?? '')
        : '';
    throw new ApiError(res.status, problemType);
  }
  return { status: res.status, data: data as T };
}

/** 利用者に見せる文。英語の title・detail は見せない（種類で決める） */
const TEXT: Record<string, string> = {
  'rate-limited': '少し時間をおいて再度お試しください。',
  'invalid-code': 'コードが違います。入力し直してください。',
  'login-failed': 'ログインに失敗しました。入力を確認してください。',
  'signup-ticket-invalid': 'この招待は無効か期限切れです。管理者に確認してください。',
  'already-registered': '登録済みです。ログインしてください。',
  'email-taken': 'このメールアドレスは使用中です。',
  'last-credential': 'ログイン手段が残らないため、削除不可です。',
  'totp-already-registered': '認証アプリは登録済みです。',
  'totp-not-registered': '認証アプリは未登録です。',
  'invalid-request': '入力内容を確認してください。',
  'invalid-verification': '入力内容を確認してください。',
  'step-up-required': '再度、本人確認が必要です。',
  'step-up-unavailable':
    'この操作にはパスキーでの本人確認が必要です。パスキーがない場合は、ログインし直してください。',
  forbidden: 'この操作は不可です。',
  'not-found': '見つかりませんでした。',
  inactive: 'この口座は現在使用不可です。',
  withdrawn: 'この口座は使用不可です。',
  cancelled: '操作は取消されました。',
  network: '通信に失敗しました。電波状況を確認して再度お試しください。',
};
const GENERIC = '問題が起きました。少し時間をおいて再度お試しください。';

/**
 * 失敗の文を決める。over は画面ごとの上書き（キーは problem の名前か、HTTP の状態の数字）。
 */
export function errorText(e: unknown, over: Record<string, string> = {}): string {
  if (!(e instanceof ApiError)) return GENERIC;
  return over[e.problem] || over[String(e.status)] || TEXT[e.problem] || GENERIC;
}

/** 提供元からの戻り（/login?error=…）の理由を文にする（Microsoft・Google・GitHub の共通） */
const LOGIN_ERROR: Record<string, string> = {
  microsoft: 'Microsoft でのログインに失敗しました。再度お試しください。',
  microsoft_first: 'Google・GitHub は、Microsoft（学校のアカウント）の接続後に使えます。',
  conflict:
    'このアカウントは他の人の Kosensai ID に接続済みのため、ログイン不可。管理者に連絡してください。',
  email_unverified:
    '提供元でメールアドレスが未確認のため、ログイン不可。確認後に再度お試しください。',
  login_failed: 'ログインに失敗しました。再度お試しください。',
  'signup-ticket-invalid': TEXT['signup-ticket-invalid'] ?? '',
};

export function loginErrorText(code: string): string {
  return LOGIN_ERROR[code] || LOGIN_ERROR.login_failed || GENERIC;
}

/** 連携（設定の画面）の失敗の理由を文にする */
const LINK_ERROR: Record<string, string> = {
  conflict: 'このアカウントは他の人に接続済みのため、接続不可。',
  email_unverified: '提供元でメールアドレスが未確認のため、接続不可。確認後に再度お試しください。',
  login_failed: '接続に失敗しました。再度お試しください。',
};

export function linkErrorText(code: string): string {
  return LINK_ERROR[code] || LINK_ERROR.login_failed || GENERIC;
}

/**
 * 戻り先（next）の検査。KOS 側や同じ画面の中の経路だけ通す。外へ出るもの・「/」だけのものは null。
 * 「//」「/\」や、タブ・改行を含むものは、ブラウザが外へ解釈しうるので通さない。
 */
export function cleanNext(raw: string | null | undefined, origin: string): string | null {
  if (typeof raw !== 'string' || raw.length === 0 || raw.length > 2048) return null;
  if (!raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) return null;
  for (const c of raw) {
    const code = c.codePointAt(0) ?? 0;
    if (code < 0x20 || code === 0x7f || /\s/.test(c)) return null;
  }
  let u: URL;
  try {
    u = new URL(raw, origin);
  } catch {
    return null;
  }
  if (u.origin !== origin || u.pathname === '/') return null;
  return u.pathname + u.search + u.hash;
}

/** 今の画面の next（なければ /settings） */
export function nextOrSettings(): string {
  return (
    cleanNext(new URLSearchParams(location.search).get('next'), location.origin) ?? '/settings'
  );
}

export function queryParam(name: string): string | null {
  return new URLSearchParams(location.search).get(name);
}

/** ログインできたあとの移動。FedCM の窓（fedcm=1）から開いたときは、true を返して閉じてもらう */
export function completeLogin(onFedcmDone: () => void): void {
  if (queryParam('fedcm') === '1') {
    onFedcmDone();
    window.close();
    return;
  }
  location.assign(nextOrSettings());
}

/** FedCM の窓（continue_on で開いた画面）で使える、ブラウザの口 */
interface FedCMWindow {
  IdentityProvider?: { resolve?: (token: string) => Promise<void>; close?: () => void };
}

/**
 * 同意に答えたあとの移動。ふつうは結果の URL へ進む。
 * FedCM の窓（fedcm=1）では、認可コードを元の画面に渡して窓を閉じる（窓の中でアプリを開かない）。
 */
export async function finishConsent(redirectUrl: string): Promise<void> {
  const idp = (globalThis as FedCMWindow).IdentityProvider;
  if (queryParam('fedcm') === '1' && idp?.resolve && idp.close) {
    const code = new URL(redirectUrl).searchParams.get('code');
    if (code) await idp.resolve(code);
    else idp.close();
    return;
  }
  location.assign(redirectUrl);
}

/** 日時を日本語の短い形にする */
export function dateJa(iso: string | null | undefined): string {
  if (!iso) return '';
  const d = new Date(iso);
  return Number.isNaN(d.getTime())
    ? ''
    : d.toLocaleString('ja-JP', { dateStyle: 'medium', timeStyle: 'short' });
}

// ---- パスキー（WebAuthn）。サーバーとは JSON（base64url）でやり取りする ----

export const passkeysAvailable = (): boolean =>
  typeof window !== 'undefined' &&
  typeof window.PublicKeyCredential !== 'undefined' &&
  typeof navigator.credentials !== 'undefined';

interface RawDescriptor {
  id: string;
  type: PublicKeyCredentialType;
  transports?: AuthenticatorTransport[];
}

interface RawCreationOptions extends Omit<
  PublicKeyCredentialCreationOptions,
  'challenge' | 'user' | 'excludeCredentials'
> {
  challenge: string;
  user: Omit<PublicKeyCredentialUserEntity, 'id'> & { id: string };
  excludeCredentials?: RawDescriptor[];
}

interface RawRequestOptions extends Omit<
  PublicKeyCredentialRequestOptions,
  'challenge' | 'allowCredentials'
> {
  challenge: string;
  allowCredentials?: RawDescriptor[];
}

function bytesFromB64u(s: string): ArrayBuffer {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/');
  const bin = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
}

function b64uFromBuffer(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf);
  let s = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

const descriptors = (list?: RawDescriptor[]): PublicKeyCredentialDescriptor[] | undefined =>
  Array.isArray(list) ? list.map((d) => ({ ...d, id: bytesFromB64u(d.id) })) : undefined;

function creationOptions(pk: RawCreationOptions): CredentialCreationOptions {
  const { excludeCredentials, challenge, user, ...rest } = pk;
  const out: PublicKeyCredentialCreationOptions = {
    ...rest,
    challenge: bytesFromB64u(challenge),
    user: { ...user, id: bytesFromB64u(user.id) },
  };
  const exclude = descriptors(excludeCredentials);
  if (exclude) out.excludeCredentials = exclude;
  return { publicKey: out };
}

function requestOptions(pk: RawRequestOptions): CredentialRequestOptions {
  const { allowCredentials, challenge, ...rest } = pk;
  const out: PublicKeyCredentialRequestOptions = { ...rest, challenge: bytesFromB64u(challenge) };
  const allow = descriptors(allowCredentials);
  if (allow) out.allowCredentials = allow;
  return { publicKey: out };
}

function credentialJSON(c: PublicKeyCredential): Record<string, unknown> {
  const r = c.response;
  const response: Record<string, unknown> = { clientDataJSON: b64uFromBuffer(r.clientDataJSON) };
  if ('attestationObject' in r) {
    const att = r as AuthenticatorAttestationResponse;
    response.attestationObject = b64uFromBuffer(att.attestationObject);
    response.transports = typeof att.getTransports === 'function' ? att.getTransports() : [];
  } else {
    const ass = r as AuthenticatorAssertionResponse;
    response.authenticatorData = b64uFromBuffer(ass.authenticatorData);
    response.signature = b64uFromBuffer(ass.signature);
    if (ass.userHandle) response.userHandle = b64uFromBuffer(ass.userHandle);
  }
  return {
    id: c.id,
    rawId: b64uFromBuffer(c.rawId),
    type: c.type,
    authenticatorAttachment: c.authenticatorAttachment ?? undefined,
    clientExtensionResults: c.getClientExtensionResults(),
    response,
  };
}

/** 取り消し（閉じた・時間切れ）を、利用者向けの失敗に変える */
async function ceremony(fn: () => Promise<Credential | null>): Promise<PublicKeyCredential> {
  try {
    const out = await fn();
    if (!out || !(out instanceof PublicKeyCredential)) throw new ApiError(0, 'cancelled');
    return out;
  } catch (e) {
    if (e instanceof ApiError) throw e;
    if (e instanceof Error && (e.name === 'NotAllowedError' || e.name === 'AbortError')) {
      throw new ApiError(0, 'cancelled');
    }
    throw e;
  }
}

/** パスキーでログインする（成功したら、セッションができている） */
export async function passkeyLogin(): Promise<void> {
  const { data } = await api<{ publicKey: RawRequestOptions }>('/auth/passkey/options', {
    method: 'POST',
  });
  const cred = await ceremony(() => navigator.credentials.get(requestOptions(data.publicKey)));
  await api('/auth/passkey/verify', { method: 'POST', body: credentialJSON(cred) });
}

async function passkeyStepUp(): Promise<void> {
  const { data } = await api<{ publicKey: RawRequestOptions }>('/auth/step-up/passkey/options', {
    method: 'POST',
  });
  const cred = await ceremony(() => navigator.credentials.get(requestOptions(data.publicKey)));
  await api('/auth/step-up/passkey/verify', { method: 'POST', body: credentialJSON(cred) });
}

/** 再認証が要る操作は、パスキーで本人確認してから1回だけ再試行する。パスキーがなければ止まる */
export async function withStepUp<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn();
  } catch (e) {
    if (!(e instanceof ApiError) || e.problem !== 'step-up-required') throw e;
  }
  try {
    await passkeyStepUp();
  } catch (e) {
    if (e instanceof ApiError && e.problem === 'cancelled') throw e;
    throw new ApiError(0, 'step-up-unavailable');
  }
  return fn();
}

/** パスキーを作って登録する */
export async function registerPasskey(nickname?: string): Promise<void> {
  const { data } = await withStepUp(() =>
    api<{ publicKey: RawCreationOptions }>('/me/passkeys/options', { method: 'POST' }),
  );
  const cred = await ceremony(() => navigator.credentials.create(creationOptions(data.publicKey)));
  const body: { credential: Record<string, unknown>; nickname?: string } = {
    credential: credentialJSON(cred),
  };
  if (nickname) body.nickname = nickname;
  await api('/me/passkeys', { method: 'POST', body });
}
