import { requestFedCMCode } from '@kosensai/sso';
import { safeNext } from './auth';

/**
 * KOS の FedCM のログイン（SPEC-07 07-FR-10）: 開始（PAR で要求を送る）→ ブラウザの FedCM → 完了（認可コードの交換と、KOS のセッション）。
 * PKCE の verifier は KOS のサーバーに置く（ブラウザには nonce と request_uri だけ）。
 */

/** FedCM が使えるブラウザか（IdentityCredential がある） */
export function fedcmAvailable(): boolean {
  return typeof (globalThis as { IdentityCredential?: unknown }).IdentityCredential === 'function';
}

/**
 * 結果。done は次へ。rejected は、認可コードは得たが KOS が断った（ログインの画面にエラーを出す）。
 * skipped は、FedCM が使えない・閉じた・コードが得られなかった・開始で失敗した（呼び出し側は別の画面のログインへ送る）。
 */
export type FedCMOutcome =
  { kind: 'done'; next: string } | { kind: 'rejected'; error: string } | { kind: 'skipped' };

interface StartResponse {
  config_url: string;
  client_id: string;
  nonce: string;
  params: Record<string, string>;
}

/** 開始から完了までを行う。例外は投げない（通信の失敗は、コードを得る前なら skipped、後なら rejected） */
export async function signInWithFedCM(
  next: string,
  mode?: 'button' | 'passive',
): Promise<FedCMOutcome> {
  let code: string | undefined;
  try {
    const start = await fetch(`/api/v1/auth/fedcm/start?next=${encodeURIComponent(next)}`, {
      method: 'POST',
      credentials: 'same-origin',
    });
    if (!start.ok) return { kind: 'skipped' };
    const req = (await start.json()) as StartResponse;
    code = await requestFedCMCode({
      configURL: req.config_url,
      clientId: req.client_id,
      nonce: req.nonce,
      params: req.params,
      mode,
    });
  } catch {
    return { kind: 'skipped' };
  }
  if (code === undefined) return { kind: 'skipped' };
  try {
    const done = await fetch('/api/v1/auth/fedcm/complete', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    });
    const body = (await done.json().catch(() => ({}))) as { next?: string; error?: string };
    if (done.ok && typeof body.next === 'string')
      return { kind: 'done', next: safeNext(body.next) };
    return { kind: 'rejected', error: body.error ?? 'unavailable' };
  } catch {
    return { kind: 'rejected', error: 'unavailable' };
  }
}
