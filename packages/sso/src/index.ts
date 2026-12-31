// @kosensai/sso: Kosensai ID へのサインイン（SPEC-07 07-FR-10）。
//
// FedCM（IdentityCredential）があれば、画面遷移もポップアップもなしに認可コードを得る（Button モードを優先）。
// なければ、PKCE 付きの OIDC のリダイレクトに切り替える。どちらでも、RP に渡すのは同じ形（code・code_verifier・redirect_uri）。
// RP のサーバーは、それを SPEC-06 のトークンエンドポイントに交換する（公開のクライアントは DPoP の証明が要る。06-FR-14）。
// code_verifier は RP のページの中だけに置き、IdP には送らない（FedCM の params に載るのは code_challenge だけ）。

/** サインインの経路 */
export type SignInVia = 'fedcm' | 'redirect';

/** RP に渡す認可コードの組（RP のサーバーがこれを交換する） */
export interface AuthorizationCodeResult {
  code: string;
  codeVerifier: string;
  redirectUri: string;
  clientId: string;
  /** ID トークンの nonce の照合に使う（RP が検証する） */
  nonce: string;
  via: SignInVia;
}

export interface SignInOptions {
  /** IdP の設定ファイルの URL（例: https://accounts.nara-kosensai.com/fedcm/config.json）。IdP の origin はこの URL の origin */
  configURL: string;
  clientId: string;
  /** 登録済みの redirect_uri。リダイレクトの戻り先であり、FedCM でも交換のときに同じ値を使う */
  redirectUri: string;
  /** 既定は "openid profile email"（openid を必ず含める） */
  scope?: string;
  /** 認可コードを RP に渡す。RP はこの中でサーバーへ送る */
  onCode: (result: AuthorizationCodeResult) => void | Promise<void>;
}

/** リダイレクトの戻りの処理が失敗したときの理由 */
export type SignInFailure =
  'no-pending-request' | 'state-mismatch' | 'issuer-mismatch' | 'missing-code' | 'denied';

export class SignInError extends Error {
  readonly reason: SignInFailure;

  constructor(reason: SignInFailure, message: string) {
    super(message);
    this.name = 'SignInError';
    this.reason = reason;
  }
}

const DEFAULT_SCOPE = 'openid profile email';
/** リダイレクトの途中の値を置く場所（sessionStorage。認可の戻りで一度だけ使う） */
const PENDING_KEY = 'kosensai-sso:pending';

interface Pending {
  state: string;
  nonce: string;
  codeVerifier: string;
  redirectUri: string;
  clientId: string;
  issuer: string;
}

// ---- 乱数と PKCE（RFC 7636） ----

const base64url = (bytes: Uint8Array): string => {
  let s = '';
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
};

/** code_verifier（43〜128 文字。ここでは 64 文字） */
export function randomVerifier(): string {
  const b = new Uint8Array(48);
  globalThis.crypto.getRandomValues(b);
  return base64url(b);
}

/** state・nonce に使う乱数 */
export function randomValue(): string {
  const b = new Uint8Array(16);
  globalThis.crypto.getRandomValues(b);
  return base64url(b);
}

/** code_challenge（S256） */
export async function codeChallenge(verifier: string): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest(
    'SHA-256',
    new TextEncoder().encode(verifier),
  );
  return base64url(new Uint8Array(digest));
}

// ---- FedCM ----

type FedCMCredential = { token?: unknown } | null;

interface CredentialsLike {
  get(options: unknown): Promise<FedCMCredential>;
}

function fedcmCredentials(): CredentialsLike | undefined {
  const g = globalThis as {
    IdentityCredential?: unknown;
    navigator?: { credentials?: CredentialsLike };
  };
  if (typeof g.IdentityCredential !== 'function') return undefined;
  const c = g.navigator?.credentials;
  return c && typeof c.get === 'function' ? c : undefined;
}

async function requestFedCM(
  o: SignInOptions,
  verifier: string,
  nonce: string,
): Promise<string | undefined> {
  const creds = fedcmCredentials();
  if (!creds) return undefined;
  const provider = {
    configURL: o.configURL,
    clientId: o.clientId,
    nonce,
    params: {
      code_challenge: await codeChallenge(verifier),
      code_challenge_method: 'S256',
      redirect_uri: o.redirectUri,
      scope: o.scope ?? DEFAULT_SCOPE,
    },
  };
  let cred: FedCMCredential;
  try {
    // Button モードを優先する。古いブラウザが mode を受けないときは、mode なしで頼む
    cred = await creds.get({ identity: { providers: [provider], mode: 'button' } });
  } catch (e) {
    if (!(e instanceof TypeError)) throw e;
    cred = await creds.get({ identity: { providers: [provider] } });
  }
  const token = cred?.token;
  return typeof token === 'string' && token !== '' ? token : undefined;
}

/**
 * FedCM の要求（RP のサーバーが作る。PKCE の verifier は RP のサーバーが持ち、nonce と params だけをここへ渡す）。
 * params は IdP に渡る（PAR の request_uri など）。
 */
export interface FedCMRequest {
  configURL: string;
  clientId: string;
  nonce: string;
  params: Record<string, string>;
  /** 'button'（ボタンを押したとき）・'passive'（ページを開いたとき。自動の再ログイン）。省けばブラウザの既定 */
  mode?: 'button' | 'passive';
}

/**
 * FedCM で認可コードを得る。得られたら、その認可コードを RP のサーバーに送って交換させる。
 * FedCM が使えない・利用者が閉じた・失敗した、のどれでも undefined を返す（呼び出し側がリダイレクトの入口を出す）。
 * 例外は投げない（閉じたことを画面のエラーにしないため）。
 */
export async function requestFedCMCode(r: FedCMRequest): Promise<string | undefined> {
  const creds = fedcmCredentials();
  if (!creds) return undefined;
  const provider = {
    configURL: r.configURL,
    clientId: r.clientId,
    nonce: r.nonce,
    params: r.params,
  };
  const identity = (mode?: string) => ({
    identity: { providers: [provider], ...(mode ? { mode } : {}) },
  });
  try {
    let cred: FedCMCredential;
    try {
      cred = await creds.get(identity(r.mode));
    } catch (e) {
      // mode を知らないブラウザは、TypeError で断る。mode なしで頼み直す
      if (!r.mode || !(e instanceof TypeError)) throw e;
      cred = await creds.get(identity());
    }
    const token = cred?.token;
    return typeof token === 'string' && token !== '' ? token : undefined;
  } catch {
    return undefined;
  }
}

// ---- リダイレクト（PKCE） ----

function session(): Storage {
  return globalThis.sessionStorage;
}

async function redirectToAuthorize(
  o: SignInOptions,
  verifier: string,
  nonce: string,
): Promise<void> {
  const state = randomValue();
  const issuer = new URL(o.configURL).origin;
  const pending: Pending = {
    state,
    nonce,
    codeVerifier: verifier,
    redirectUri: o.redirectUri,
    clientId: o.clientId,
    issuer,
  };
  session().setItem(PENDING_KEY, JSON.stringify(pending));
  const url = new URL('/oauth2/authorize', issuer);
  url.searchParams.set('response_type', 'code');
  url.searchParams.set('client_id', o.clientId);
  url.searchParams.set('redirect_uri', o.redirectUri);
  url.searchParams.set('scope', o.scope ?? DEFAULT_SCOPE);
  url.searchParams.set('state', state);
  url.searchParams.set('nonce', nonce);
  url.searchParams.set('code_challenge', await codeChallenge(verifier));
  url.searchParams.set('code_challenge_method', 'S256');
  globalThis.location.assign(url.toString());
}

/**
 * サインインを始める。FedCM が使えれば、その場で認可コードを得て onCode を呼ぶ。
 * 使えないとき・FedCM が失敗したとき（同意の画面が要る、利用者が拒んだ、など）は、リダイレクトに切り替える。
 * リダイレクトの後は、redirect_uri のページで completeSignIn を呼ぶ。
 */
export async function signIn(o: SignInOptions): Promise<void> {
  const verifier = randomVerifier();
  const nonce = randomValue();
  let token: string | undefined;
  try {
    token = await requestFedCM(o, verifier, nonce);
  } catch {
    token = undefined; // FedCM の拒否・失敗・中断は、リダイレクトで続ける
  }
  if (token !== undefined) {
    await o.onCode({
      code: token,
      codeVerifier: verifier,
      redirectUri: o.redirectUri,
      clientId: o.clientId,
      nonce,
      via: 'fedcm',
    });
    return;
  }
  await redirectToAuthorize(o, verifier, nonce);
}

/**
 * リダイレクトの戻り（redirect_uri のページ）を処理する。認可の戻りでなければ false。
 * state と issuer を確かめ、onCode を呼ぶ。失敗は SignInError（理由つき）。
 */
export async function completeSignIn(onCode: SignInOptions['onCode']): Promise<boolean> {
  const params = new URL(globalThis.location.href).searchParams;
  const code = params.get('code');
  const state = params.get('state');
  const error = params.get('error');
  if (!code && !state && !error) return false;
  const raw = session().getItem(PENDING_KEY);
  session().removeItem(PENDING_KEY);
  clearQuery();
  if (!raw) throw new SignInError('no-pending-request', 'no sign-in is pending in this tab');
  const pending = JSON.parse(raw) as Pending;
  if (error) throw new SignInError('denied', `sign-in was not completed: ${error}`);
  if (state !== pending.state) throw new SignInError('state-mismatch', 'state does not match');
  const iss = params.get('iss');
  if (iss !== null && iss !== pending.issuer)
    throw new SignInError('issuer-mismatch', 'issuer does not match');
  if (!code) throw new SignInError('missing-code', 'authorization code is missing');
  await onCode({
    code,
    codeVerifier: pending.codeVerifier,
    redirectUri: pending.redirectUri,
    clientId: pending.clientId,
    nonce: pending.nonce,
    via: 'redirect',
  });
  return true;
}

function clearQuery(): void {
  const h = globalThis.history as History | undefined;
  if (h && typeof h.replaceState === 'function')
    h.replaceState(null, '', globalThis.location.pathname);
}

// ---- ログインの状態（Login Status API。07-FR-09） ----

/**
 * ブラウザに、このサイトのログイン状態を知らせる（ログインの後は logged-in、ログアウトの後は logged-out）。
 * 対応しないブラウザでは何もしない。
 */
export function setLoginStatus(status: 'logged-in' | 'logged-out'): Promise<void> {
  const login = (
    globalThis.navigator as { login?: { setStatus?: (s: string) => unknown } } | undefined
  )?.login;
  const r = login?.setStatus?.(status);
  return r instanceof Promise ? r.then(() => undefined) : Promise.resolve();
}

// ログアウトの印（sessionStorage）。ログアウトの直後に開くログインの画面で、FedCM を自動で試さないため
const signedOutKey = 'kosensai-sso:signed-out';

/**
 * ログアウトの前に呼ぶ。ブラウザの FedCM の自動の再認証（auto-reauthn）を止め、直後のログインの画面で
 * 自動の試行をしないよう印を残す。これがないと、ログアウトしてもすぐ同じアカウントで戻ってしまう。
 * 例外は投げない（ログアウトを止めない）。
 */
export async function markSignedOut(): Promise<void> {
  try {
    sessionStorage.setItem(signedOutKey, '1');
  } catch {
    // 使えない環境（プライベートモードなど）は印なし
  }
  try {
    await navigator.credentials?.preventSilentAccess?.();
  } catch {
    // 対応しないブラウザは何もしない
  }
}

/** ログアウトの直後か（印を読んで消す。1回だけ真） */
export function takeSignedOut(): boolean {
  try {
    const v = sessionStorage.getItem(signedOutKey) === '1';
    sessionStorage.removeItem(signedOutKey);
    return v;
  } catch {
    return false;
  }
}
