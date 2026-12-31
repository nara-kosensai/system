// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { RegisterPage } from './Register';
import { ShopContext } from '../shopContext';
import { installFetch, json, problem, type Route } from '../../test/fakes';
import { TEXTS } from '../../lib/texts';

class SilentEventSource {
  addEventListener() {}
  close() {}
  onopen = null;
  onerror = null;
}

const shop = {
  id: '11111111-1111-4111-8111-111111111111',
  code: 'tako',
  name: 'たこ焼き店',
  status: 'open',
  mobileEnabled: true,
  locked: [],
  version: 3,
  myRole: 'manager',
  settings: { autoServeNoKitchen: false },
  participationId: undefined,
  place: undefined,
  mobileQueueLimit: undefined,
} as const;

const categories = [{ id: 'c1', name: 'フード', sort: 1 }];
const products = [
  {
    id: 'p1',
    categoryId: 'c1',
    name: 'たこ焼き',
    price: 400,
    sort: 1,
    needsKitchen: true,
    mobile: true,
    visible: true,
    soldOut: false,
    stock: 2,
    version: 1,
  },
  {
    id: 'p2',
    categoryId: 'c1',
    name: '焼きそば',
    price: 450,
    sort: 2,
    needsKitchen: true,
    mobile: true,
    visible: true,
    soldOut: true,
    version: 1,
  },
  {
    id: 'p3',
    categoryId: 'c1',
    name: 'お茶',
    price: 150,
    sort: 3,
    needsKitchen: false,
    mobile: true,
    visible: true,
    soldOut: false,
    version: 1,
  },
];
const catalog = { categories, products };
const order = {
  id: 'o',
  businessDay: '2026-12-22',
  number: 7,
  source: 'register',
  kitchenStatus: 'received',
  total: 550,
  items: [],
  createdAt: '2026-12-22T03:00:00Z',
};

function renderRegister() {
  return render(
    <MemoryRouter>
      <ShopContext.Provider
        value={{ shop: shop as never, reload: () => undefined, setShop: () => undefined }}
      >
        <RegisterPage />
      </ShopContext.Provider>
    </MemoryRouter>,
  );
}

describe('レジ（RegisterPage）', () => {
  beforeEach(() => {
    vi.stubGlobal('EventSource', SilentEventSource);
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('品切れの商品は押せず、残数の少ない商品は残りを出す', async () => {
    installFetch([{ method: 'GET', path: /\/catalog$/, respond: () => json(catalog) }]);
    renderRegister();
    const soldOut = await screen.findByRole('button', {
      name: TEXTS.common.soldOutItem('焼きそば', '450円'),
    });
    expect(soldOut).toBeDisabled();
    expect(screen.getByRole('button', { name: 'たこ焼き 400円' })).toHaveTextContent(
      TEXTS.register.stockLeft(2),
    );
  });

  it('カートの合計を税込みの円で出し、注文は同じ ID で送り直す（通信が切れたとき）', async () => {
    let attempts = 0;
    const routes: Route[] = [
      { method: 'GET', path: /\/catalog$/, respond: () => json(catalog) },
      {
        method: 'POST',
        path: /\/orders$/,
        respond: () => {
          attempts++;
          if (attempts === 1) throw new TypeError('Failed to fetch');
          return json(order, 201);
        },
      },
    ];
    const { calls } = installFetch(routes);
    renderRegister();
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'たこ焼き 400円' }));
    await user.click(screen.getByRole('button', { name: 'お茶 150円' }));
    expect(screen.getByLabelText(TEXTS.register.cart)).toHaveTextContent('合計550円');

    await user.click(screen.getByRole('button', { name: TEXTS.common.placeOrder }));
    await waitFor(() => expect(screen.getByTestId('call-number')).toHaveTextContent('7'));

    const posts = calls.filter((c) => c.method === 'POST');
    expect(posts).toHaveLength(2);
    const ids = posts.map((p) => (p.body as { id: string }).id);
    expect(ids[0]).toBe(ids[1]);
    expect(ids[0]).toMatch(/^[0-9a-f-]{36}$/);
    expect((posts[0]?.body as { lines: unknown }).lines).toEqual([
      { productId: 'p1', qty: 1 },
      { productId: 'p3', qty: 1 },
    ]);
  });

  it('隠した商品は出さず、アレルゲンの未登録・該当なしを区別して出す', async () => {
    const list = [
      { ...products[0], allergens: ['wheat', 'egg'] },
      { ...products[1], visible: false },
      { ...products[2], allergens: [] },
      {
        id: 'p4',
        name: 'ラムネ',
        price: 100,
        sort: 4,
        needsKitchen: false,
        mobile: true,
        visible: true,
        soldOut: false,
        version: 1,
      },
    ];
    installFetch([
      { method: 'GET', path: /\/catalog$/, respond: () => json({ categories, products: list }) },
    ]);
    renderRegister();
    expect(await screen.findByText(TEXTS.allergen.list('小麦・卵'))).toBeInTheDocument();
    expect(screen.getByText(TEXTS.allergen.none)).toBeInTheDocument();
    expect(screen.getByText(TEXTS.allergen.unregistered)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /焼きそば/ })).toBeNull();
  });

  it('キーボードだけで注文できる（番号で足す・Shift で減らす・Enter で確定。21-FR-27）', async () => {
    const { calls } = installFetch([
      { method: 'GET', path: /\/catalog$/, respond: () => json(catalog) },
      { method: 'POST', path: /\/orders$/, respond: () => json(order, 201) },
    ]);
    renderRegister();
    await screen.findByRole('button', { name: 'お茶 150円' });
    const user = userEvent.setup();
    // 1 = たこ焼き（残り2なので3回目は足さない）、2 = 品切れ、3 = お茶、9 = 商品なし
    await user.keyboard('[Digit1][Digit1][Digit1][Digit2][Digit3][Digit3][Digit9]');
    await user.keyboard('{Shift>}[Digit3]{/Shift}');
    expect(screen.getByLabelText(TEXTS.register.cart)).toHaveTextContent('合計950円');
    await user.keyboard('{Enter}');
    await waitFor(() => expect(screen.getByTestId('call-number')).toHaveTextContent('7'));
    const posts = calls.filter((c) => c.method === 'POST');
    expect(posts).toHaveLength(1);
    expect((posts[0]?.body as { lines: unknown }).lines).toEqual([
      { productId: 'p1', qty: 2 },
      { productId: 'p3', qty: 1 },
    ]);
  });

  it('マウスで選んだあとの Enter は、商品を足さずに注文を確定する', async () => {
    const { calls } = installFetch([
      { method: 'GET', path: /\/catalog$/, respond: () => json(catalog) },
      { method: 'POST', path: /\/orders$/, respond: () => json(order, 201) },
    ]);
    renderRegister();
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'お茶 150円' }));
    await user.keyboard('{Enter}');
    await waitFor(() => expect(screen.getByTestId('call-number')).toBeInTheDocument());
    const posts = calls.filter((c) => c.method === 'POST');
    expect((posts[0]?.body as { lines: unknown }).lines).toEqual([{ productId: 'p3', qty: 1 }]);
  });

  it('品切れの応答（409）は、メニューを読み直し、注文は作られない', async () => {
    const routes: Route[] = [
      { method: 'GET', path: /\/catalog$/, respond: () => json(catalog) },
      {
        method: 'POST',
        path: /\/orders$/,
        respond: () => problem(409, 'pos-sold-out', 'sold out'),
      },
    ];
    const { calls } = installFetch(routes);
    renderRegister();
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'お茶 150円' }));
    await user.click(screen.getByRole('button', { name: TEXTS.common.placeOrder }));
    await waitFor(() => expect(calls.filter((c) => c.method === 'GET').length).toBeGreaterThan(1));
    expect(screen.queryByTestId('call-number')).toBeNull();
  });
});
