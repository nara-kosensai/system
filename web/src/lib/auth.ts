import { markSignedOut } from '@kosensai/sso';
/**
 * ログインとログアウト（SPEC-03。KOSENSAI_ID_PLAN.md §5 の 5）。
 * KOS は Kosensai ID（accounts）の RP。パスキー・2段階認証・外部アカウントなどのログインの手段は Kosensai ID が持つので、
 * KOS の画面では扱わない。
 */
import { useEffect, useState } from 'react';
import { ApiError } from '@/api';
import { clearPwaCaches } from '@/lib/pwaCache';
import { TEXTS } from './texts';

/** Kosensai ID（accounts）の公開の URL。ビルド時に VITE_ACCOUNTS_URL で変える */
export const ACCOUNTS_URL: string =
  (import.meta.env.VITE_ACCOUNTS_URL as string | undefined) || 'https://accounts.nara-kosensai.com';

export type AuthFeatures = {
  devLogin: boolean;
  /** ログインの機関が Microsoft Entra ID（学校の Microsoft アカウント）。Kosensai ID は使わない */
  entra: boolean;
};

/** Microsoft アカウントのセキュリティの画面（Entra ID でログインするとき、設定の案内の行き先） */
export const MICROSOFT_SECURITY_URL = 'https://mysignins.microsoft.com/security-info';

let featuresPromise: Promise<AuthFeatures> | null = null;

/** 使えるログイン手段（1回だけ取得する） */
export function fetchAuthFeatures(): Promise<AuthFeatures> {
  featuresPromise ??= fetch('/api/v1/meta')
    .then(async (res) => (res.ok ? ((await res.json()) as { features: string[] }).features : []))
    .catch(() => [] as string[])
    .then((f) => ({
      devLogin: f.includes('auth:dev-login'),
      entra: f.includes('auth:entra'),
    }));
  return featuresPromise;
}

export function useAuthFeatures(): AuthFeatures | null {
  const [f, setF] = useState<AuthFeatures | null>(null);
  useEffect(() => {
    void fetchAuthFeatures().then(setF);
  }, []);
  return f;
}

export type IdentityMe = {
  id: string;
  legacyId?: number;
  email: string;
  name: string;
  isAdmin: boolean;
  aal: 'aal1' | 'aal2';
  amr: string[];
};

/** RFC 9457 の問題の type の末尾（login-failed など） */
export class ProblemError extends ApiError {
  constructor(
    message: string,
    status: number,
    public problem: string,
    /** 422 invalid-draft などの、項目ごとの問題（pointer・message・keyword） */
    public fields: { pointer: string; message: string; keyword: string }[] = [],
  ) {
    super(message, status);
  }
  /** 409 rule-violation の決まりの名前（例 exclusive-role。団体の登録の決まり） */
  rule?: string;
}

export async function v1<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  headers?: Record<string, string>,
): Promise<T> {
  const { status, body: data } = await v1Status<T>(path, method, body, headers);
  if (status === 204 || status === 202) return undefined as T;
  return data as T;
}

/**
 * 応答の状態と本文を返す版（202 で本文を返す操作・承認の取り消しの依頼で使う）。
 * 失敗は v1 と同じく ProblemError で投げる。
 */
export async function v1Status<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  headers?: Record<string, string>,
): Promise<{ status: number; body: T | undefined }> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    headers: {
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...headers,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    const p = (await res.json().catch(() => ({}))) as {
      type?: string;
      title?: string;
      fields?: { pointer: string; message: string; keyword: string }[];
      rule?: string;
    };
    const kind = p.type?.split('/').pop() ?? '';
    const err = new ProblemError(
      kind === 'impersonation-forbidden'
        ? TEXTS.auth.impersonationForbidden
        : (p.title ?? TEXTS.auth.errorOccurred),
      res.status,
      kind,
      p.fields ?? [],
    );
    err.rule = p.rule;
    throw err;
  }
  if (res.status === 204) return { status: res.status, body: undefined };
  const text = await res.text();
  return { status: res.status, body: text ? (JSON.parse(text) as T) : undefined };
}

/** KOS のログインの入口。Kosensai ID へ送り、戻ってから next へ進む。通常のリンクで開く（全画面の遷移） */
export function loginHref(next: string): string {
  return `/api/v1/auth/login?next=${encodeURIComponent(next)}`;
}

/** 重い操作の前の再認証（Kosensai ID で aal2 を確かめ直し、いまのセッションに写す。03-FR-60） */
export function reauthHref(next: string): string {
  return `/api/v1/auth/reauth?acr=aal2&next=${encodeURIComponent(next)}`;
}

/** 戻り先に使えるのは、KOS の中の path だけ（外のサイトへは飛ばさない） */
export function safeNext(raw: string | null): string {
  return raw && raw.startsWith('/') && !raw.startsWith('//') ? raw : '/';
}

/**
 * ログアウト。KOS のログアウトに通常のフォームで POST し、戻りのリダイレクトに従う
 * （KOS のセッションを終え、Kosensai ID のセッションもその中で終わる）。
 */
export async function logout(): Promise<void> {
  await clearPwaCaches();
  await markSignedOut();
  const form = document.createElement('form');
  form.method = 'POST';
  form.action = '/api/v1/auth/logout';
  document.body.append(form);
  form.submit();
}
