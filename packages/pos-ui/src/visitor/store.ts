/**
 * 来場者の端末に残すもの（ログインなし）。
 * - deviceId: 端末で作った乱数（同じ端末の未受け取りの上限に使う。サーバーは値そのものを使うだけ）
 * - 注文のトークン（秘密の URL。推測できない 128 ビット以上）: 同じ端末で開き直すと自分の注文が出る（21-FR-51）
 * 個人の情報（名前・電話番号）は持たない（21-NFR-04）。
 */
const DEVICE_KEY = 'pos-m-device';
const ORDERS_KEY = 'pos-m-orders';

export type SavedOrder = {
  token: string;
  id: string;
  shopCode: string;
  shopName: string;
  number: number;
  createdAt: string;
};

function randomBase64Url(bytes: number): string {
  const buf = new Uint8Array(new ArrayBuffer(bytes));
  crypto.getRandomValues(buf);
  let bin = '';
  for (const b of buf) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

export function deviceId(): string {
  const saved = localStorage.getItem(DEVICE_KEY);
  if (saved && saved.length >= 16) return saved;
  const created = randomBase64Url(18);
  localStorage.setItem(DEVICE_KEY, created);
  return created;
}

/** 注文のトークン（32 バイト。base64url で 43 文字） */
export function newToken(): string {
  return randomBase64Url(32);
}

export function savedOrders(): SavedOrder[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(ORDERS_KEY) ?? '[]') as unknown;
    return Array.isArray(parsed) ? (parsed as SavedOrder[]) : [];
  } catch {
    return [];
  }
}

export function saveOrder(order: SavedOrder): void {
  const next = [order, ...savedOrders().filter((o) => o.token !== order.token)].slice(0, 20);
  localStorage.setItem(ORDERS_KEY, JSON.stringify(next));
}

export function forgetOrder(token: string): void {
  localStorage.setItem(ORDERS_KEY, JSON.stringify(savedOrders().filter((o) => o.token !== token)));
}
