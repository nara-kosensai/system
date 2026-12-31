/** 人が入れた URL を整える。このアプリの URL は / からのパスにし、使えないものは null */
export function normalizeUrl(raw: string): string | null {
  const s = raw.trim();
  if (s === '' || /\s/.test(s)) return null;
  if (s.startsWith('/') && !s.startsWith('//')) return s;
  if (/^(mailto|tel):./i.test(s)) return s;
  // 「example.com/a」のように https:// を省いたもの
  const withScheme = /^[a-z][a-z0-9+.-]*:/i.test(s)
    ? s
    : /^[^/]+\.[^/.]+(\/|$)/.test(s)
      ? `https://${s}`
      : null;
  if (!withScheme) return null;
  try {
    const url = new URL(withScheme);
    if (url.protocol !== 'https:' && url.protocol !== 'http:') return null;
    return url.origin === globalThis.location?.origin
      ? url.pathname + url.search + url.hash
      : url.href;
  } catch {
    return null;
  }
}
