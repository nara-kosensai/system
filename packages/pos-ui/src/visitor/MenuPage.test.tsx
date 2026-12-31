// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MenuPage } from './MenuPage';
import { savedOrders } from './store';
import { installFetch, json, problem, type Route } from '../test/fakes';
import { TEXTS } from '../lib/texts';

class SilentEventSource {
  addEventListener() {}
  close() {}
  onopen = null;
  onerror = null;
}

const menu = {
  shop: { code: 'tako', name: 'たこ焼き店', place: '体育館' },
  accepting: true,
  waiting: 1,
  categories: [{ id: 'c1', name: 'フード', sort: 1 }],
  products: [
    { id: 'p1', categoryId: 'c1', name: 'たこ焼き', price: 400, soldOut: false },
    { id: 'p2', categoryId: 'c1', name: '焼きそば', price: 450, soldOut: true },
  ],
  limits: { perItem: 10, total: 20 },
};

const placed = {
  shopCode: 'tako',
  shopName: 'たこ焼き店',
  number: 12,
  kitchenStatus: 'received',
  items: [{ name: 'たこ焼き', unitPrice: 400, qty: 2 }],
  total: 800,
  ahead: 3,
  cancellable: true,
  createdAt: '2026-12-22T03:00:00Z',
};

describe('来場者のメニューと注文（MenuPage）', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.stubGlobal('EventSource', SilentEventSource);
    vi.spyOn(globalThis.crypto, 'getRandomValues');
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('品切れの商品は選べない（押せない）', async () => {
    installFetch([{ method: 'GET', path: /\/public\/shops\/tako$/, respond: () => json(menu) }]);
    render(<MenuPage code="tako" navigate={() => undefined} />);
    expect(
      await screen.findByRole('button', { name: TEXTS.common.soldOutItem('焼きそば', '450円') }),
    ).toBeDisabled();
    expect(screen.getByRole('button', { name: 'たこ焼き 400円' })).toBeEnabled();
  });

  it('アレルゲンを出し、未登録を「該当なし」と見せない（21-FR-10）', async () => {
    const products = [{ ...menu.products[0], allergens: ['wheat', 'cashew'] }, menu.products[1]];
    installFetch([
      { method: 'GET', path: /\/public\/shops\/tako$/, respond: () => json({ ...menu, products }) },
    ]);
    render(<MenuPage code="tako" navigate={() => undefined} />);
    expect(
      await screen.findByText(TEXTS.allergen.list('小麦・カシューナッツ')),
    ).toBeInTheDocument();
    expect(screen.getByText(TEXTS.allergen.unregistered)).toBeInTheDocument();
    expect(screen.queryByText(/該当なし/)).toBeNull();
  });

  it('注文は ID と秘密のトークンを端末で作り、通信が切れたら同じもので送り直して、番号と保存を出す', async () => {
    let attempts = 0;
    const routes: Route[] = [
      { method: 'GET', path: /\/public\/shops\/tako$/, respond: () => json(menu) },
      {
        method: 'POST',
        path: /\/public\/shops\/tako\/orders$/,
        respond: () => {
          attempts++;
          if (attempts === 1) throw new TypeError('Failed to fetch');
          return json(placed, 201);
        },
      },
    ];
    const { calls } = installFetch(routes);
    render(<MenuPage code="tako" navigate={() => undefined} />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'たこ焼き 400円' }));
    await user.click(screen.getByRole('button', { name: 'たこ焼き 400円' }));
    expect(screen.getByText(TEXTS.menu.itemCount(2))).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: TEXTS.common.placeOrder }));
    expect(await screen.findByLabelText(TEXTS.menu.callNumber(12))).toHaveTextContent('12');

    const posts = calls.filter((c) => c.method === 'POST');
    expect(posts).toHaveLength(2);
    const first = posts[0]?.body as { id: string; token: string; deviceId: string };
    const second = posts[1]?.body as { id: string; token: string };
    expect(second.id).toBe(first.id);
    expect(second.token).toBe(first.token);
    expect(first.token.length).toBeGreaterThanOrEqual(22);
    expect(first.deviceId.length).toBeGreaterThanOrEqual(16);

    const saved = savedOrders();
    expect(saved).toHaveLength(1);
    expect(saved[0]?.token).toBe(first.token);
  });

  it('受付が止まっているときは注文できず、理由を出す', async () => {
    installFetch([
      {
        method: 'GET',
        path: /\/public\/shops\/tako$/,
        respond: () => json({ ...menu, accepting: false, closedReason: 'queue_full' }),
      },
    ]);
    render(<MenuPage code="tako" navigate={() => undefined} />);
    expect(await screen.findByText(TEXTS.menu.queueFull)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: TEXTS.menu.stoppedButton })).toBeDisabled();
  });

  it('409 の受付停止は、画面に理由を出して注文は残らない', async () => {
    const routes: Route[] = [
      { method: 'GET', path: /\/public\/shops\/tako$/, respond: () => json(menu) },
      {
        method: 'POST',
        path: /\/orders$/,
        respond: () => problem(409, 'pos-mobile-closed', 'closed'),
      },
    ];
    installFetch(routes);
    render(<MenuPage code="tako" navigate={() => undefined} />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'たこ焼き 400円' }));
    await user.click(screen.getByRole('button', { name: TEXTS.common.placeOrder }));
    expect(await screen.findByText(/受付停止中|受け付けを止め|受け付けてい/)).toBeInTheDocument();
    expect(savedOrders()).toHaveLength(0);
  });
});
