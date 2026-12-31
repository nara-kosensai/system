import { describe, expect, it } from 'vitest';
import {
  MAX_QTY_PER_LINE,
  canAddOne,
  cartSummary,
  changeQty,
  pruneCart,
  validateForOrder,
  type CartProduct,
} from './cart';

const tea: CartProduct = { id: 'tea', name: 'お茶', price: 150, soldOut: false, stock: null };
const takoyaki: CartProduct = {
  id: 'tako',
  name: 'たこ焼き',
  price: 400,
  soldOut: false,
  stock: 2,
};
const soldOut: CartProduct = {
  id: 'out',
  name: '売り切れ',
  price: 300,
  soldOut: true,
  stock: null,
};
const products = [tea, takoyaki, soldOut];

describe('カートの合計', () => {
  it('数量 × 単価 の合計と点数を出す（税込みの円）', () => {
    let cart = changeQty({}, 'tea', 2);
    cart = changeQty(cart, 'tako', 1);
    const s = cartSummary(cart, products);
    expect(s.total).toBe(150 * 2 + 400);
    expect(s.count).toBe(3);
    expect(s.lines.map((l) => l.subtotal)).toEqual([300, 400]);
  });

  it('数量は 0 で行が消え、上限（99）を超えない', () => {
    let cart = changeQty({}, 'tea', 1);
    cart = changeQty(cart, 'tea', -1);
    expect(cart).toEqual({});
    cart = changeQty({}, 'tea', 500);
    expect(cart.tea).toBe(MAX_QTY_PER_LINE);
  });

  it('商品の一覧にない行は合計に入れない', () => {
    expect(cartSummary({ ghost: 3 }, products).total).toBe(0);
  });
});

describe('品切れ', () => {
  it('品切れの商品は入れられない（canAddOne は false）', () => {
    expect(canAddOne({}, soldOut)).toBe(false);
  });

  it('残数の上限まで入れられ、それ以上は入れられない', () => {
    expect(canAddOne({ tako: 1 }, takoyaki)).toBe(true);
    expect(canAddOne({ tako: 2 }, takoyaki)).toBe(false);
  });

  it('品切れになった商品はカートから外れ、残数を超えた数は残数まで下がる', () => {
    const cart = { tea: 2, tako: 5, out: 1 };
    const changed = pruneCart(cart, [tea, { ...takoyaki, stock: 2 }, soldOut]);
    expect(changed).toEqual({ tea: 2, tako: 2 });
    expect(pruneCart({ tea: 1 }, [{ ...tea, soldOut: true }])).toEqual({});
  });
});

describe('注文の検査', () => {
  it('空・30種類を超える・99個を超えるものは送らない', () => {
    expect(validateForOrder({})).toBe('商品を選択してください');
    const many = Object.fromEntries(Array.from({ length: 31 }, (_, i) => [`p${i}`, 1]));
    expect(validateForOrder(many)).toMatch(/30種類/);
    expect(validateForOrder({ tea: 100 })).toMatch(/99個/);
    expect(validateForOrder({ tea: 2 })).toBeNull();
  });
});

describe('来場者の上限（1品あたり・合計）', () => {
  it('1品あたりの上限を超えて入れられない', () => {
    expect(changeQty({}, 'tea', 50, 10).tea).toBe(10);
    expect(canAddOne({ tea: 10 }, tea, 10)).toBe(false);
    expect(canAddOne({ tea: 9 }, tea, 10)).toBe(true);
  });
});
