/**
 * ログインのあとに戻る先（next）を安全にする。
 * POS の中の path（/ で始まり、// や /\ で始まらない）だけを通し、外のサイトへは飛ばさない（オープンリダイレクトを防ぐ）。
 */
export function safeNext(raw: string | null | undefined, fallback = '/'): string {
  if (!raw) return fallback;
  // 制御文字・バックスラッシュ・全角の / は拒否する（ブラウザによって外へ飛ぶ形を防ぐ）
  if (hasControlOrBackslash(raw) || raw.includes('／')) return fallback;
  if (!raw.startsWith('/') || raw.startsWith('//')) return fallback;
  return raw;
}

/** Kosensai ID へのログインの入口（通常のリンクで開く。戻り先は safeNext で整える） */
export function loginHref(next: string): string {
  return `/api/v1/auth/login?next=${encodeURIComponent(safeNext(next))}`;
}

/** 店舗側のログインの画面（SPA の /login。FedCM を先に試し、別の入口（リダイレクト）も残す。戻り先は safeNext で整える） */
export function loginPageHref(next: string): string {
  return `/login?next=${encodeURIComponent(safeNext(next))}`;
}

/** 重い操作の前の再認証（パスキーか2段階認証を求める。戻り先は safeNext で整える） */
export function reauthHref(next: string): string {
  return `/api/v1/auth/reauth?acr=aal2&next=${encodeURIComponent(safeNext(next))}`;
}

function hasControlOrBackslash(s: string): boolean {
  for (const ch of s) {
    const code = ch.charCodeAt(0);
    if (code < 0x20 || code === 0x7f || ch === '\\') return true;
  }
  return false;
}
