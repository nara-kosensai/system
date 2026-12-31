/**
 * レジのカートの計算（21-FR-20）。純粋な関数だけにして、画面の表示と注文の送信で同じ計算を使う。
 * 数量は商品ごとに 1〜99、1回の注文は 30 行まで（サーバーの上限と同じ）。
 * 品切れの商品は入れられず、カートにあっても合計と注文から外す（pruneCart）。
 */
export const MAX_QTY_PER_LINE = 99;
export const MAX_LINES = 30;

export type Cart = Readonly<Record<string, number>>;

export type CartProduct = {
  id: string;
  name: string;
  price: number;
  soldOut: boolean;
  /** 残数。省略（null）は数えない商品 */
  stock?: number | null;
};

export type CartLine = {
  productId: string;
  name: string;
  unitPrice: number;
  qty: number;
  subtotal: number;
};

/** 商品の数量を増やす（delta は負にもできる）。0 以下になったら行を消し、上限を超えない */
export function changeQty(
  cart: Cart,
  productId: string,
  delta: number,
  perItem: number = MAX_QTY_PER_LINE,
): Cart {
  const current = cart[productId] ?? 0;
  const next = Math.max(0, Math.min(perItem, current + delta));
  const out: Record<string, number> = { ...cart };
  if (next === 0) delete out[productId];
  else out[productId] = next;
  return out;
}

/** 今の数量で、この商品をもう1つ入れられるか（品切れ・残数を見る） */
export function canAddOne(
  cart: Cart,
  product: CartProduct,
  perItem: number = MAX_QTY_PER_LINE,
): boolean {
  if (product.soldOut) return false;
  const qty = cart[product.id] ?? 0;
  if (qty >= perItem) return false;
  return product.stock == null || qty < product.stock;
}

/** 品切れ・表示されていない商品を、カートから外す（メニューが変わったとき） */
export function pruneCart(cart: Cart, products: readonly CartProduct[]): Cart {
  const byId = new Map(products.map((p) => [p.id, p]));
  const out: Record<string, number> = {};
  for (const [id, qty] of Object.entries(cart)) {
    const p = byId.get(id);
    if (!p || p.soldOut) continue;
    const capped = p.stock == null ? qty : Math.min(qty, Math.max(0, p.stock));
    if (capped > 0) out[id] = capped;
  }
  return out;
}

/** カートの行と合計（円・税込み）。商品の一覧にない行は出さない */
export function cartSummary(cart: Cart, products: readonly CartProduct[]) {
  const byId = new Map(products.map((p) => [p.id, p]));
  const lines: CartLine[] = [];
  for (const [id, qty] of Object.entries(cart)) {
    const p = byId.get(id);
    if (!p || qty <= 0) continue;
    lines.push({ productId: id, name: p.name, unitPrice: p.price, qty, subtotal: p.price * qty });
  }
  const total = lines.reduce((sum, l) => sum + l.subtotal, 0);
  const count = lines.reduce((sum, l) => sum + l.qty, 0);
  return { lines, total, count };
}

/** 注文として送れるか（空・行数・数量の上限）。送れない理由を返す（送れるなら null） */
export function validateForOrder(cart: Cart): string | null {
  const entries = Object.entries(cart).filter(([, q]) => q > 0);
  if (entries.length === 0) return '商品を選択してください';
  if (entries.length > MAX_LINES) return `1回の注文は${MAX_LINES}種類までです`;
  if (entries.some(([, q]) => q > MAX_QTY_PER_LINE))
    return `同じ商品は${MAX_QTY_PER_LINE}個までです`;
  return null;
}

/** 2つのカートが同じ中身か（数量の違い・商品の違い） */
export function sameCart(a: Cart, b: Cart): boolean {
  const ka = Object.keys(a).filter((k) => (a[k] ?? 0) > 0);
  const kb = Object.keys(b).filter((k) => (b[k] ?? 0) > 0);
  return ka.length === kb.length && ka.every((k) => a[k] === b[k]);
}
