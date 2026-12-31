// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { ProductsPage } from './Products';
import { ShopContext } from '../shopContext';
import { installFetch, json } from '../../test/fakes';
import { TEXTS } from '../../lib/texts';

class SilentEventSource {
  addEventListener() {}
  close() {}
  onopen = null;
  onerror = null;
}

const shop = {
  id: 's1',
  code: 'tako',
  name: 'たこ焼き店',
  status: 'open',
  mobileEnabled: true,
  locked: [],
  version: 1,
  myRole: 'manager',
  settings: { autoServeNoKitchen: false },
};
const base = {
  price: 400,
  sort: 1,
  needsKitchen: true,
  mobile: true,
  visible: true,
  soldOut: false,
  version: 3,
};
const products = [
  { ...base, id: 'p1', name: 'たこ焼き', allergens: ['wheat'] },
  { ...base, id: 'p2', name: 'お茶' },
];

function setup() {
  const { calls } = installFetch([
    { method: 'GET', path: /\/catalog$/, respond: () => json({ categories: [], products }) },
    {
      method: 'PUT',
      path: /\/products\/order$/,
      respond: () => new Response(null, { status: 204 }),
    },
    { method: 'PATCH', path: /\/products\/p\d$/, respond: () => json(products[0]) },
  ]);
  render(
    <MemoryRouter>
      <ShopContext.Provider
        value={{ shop: shop as never, reload: () => undefined, setShop: () => undefined }}
      >
        <ProductsPage />
      </ShopContext.Provider>
    </MemoryRouter>,
  );
  return { calls, user: userEvent.setup() };
}

describe('商品・在庫（ProductsPage）', () => {
  beforeEach(() => vi.stubGlobal('EventSource', SilentEventSource));
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('並び替えて、すべての商品の id を新しい順で送る（21-FR-15）', async () => {
    const { calls, user } = setup();
    await user.click(await screen.findByRole('button', { name: TEXTS.products.sortButton }));
    await user.click(await screen.findByRole('button', { name: TEXTS.sortDialog.moveUp('お茶') }));
    await user.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ productIds: ['p2', 'p1'] }),
    );
  });

  it('アレルゲンを選んで保存する。登録をやめると未登録に戻す（21-FR-10）', async () => {
    const { calls, user } = setup();
    await user.click(
      await screen.findByRole('button', { name: TEXTS.products.editItem('たこ焼き') }),
    );
    await user.click(await screen.findByRole('checkbox', { name: '卵' }));
    await user.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'PATCH')?.body).toMatchObject({
        allergens: ['wheat', 'egg'],
      }),
    );

    await user.click(
      await screen.findByRole('button', { name: TEXTS.products.editItem('たこ焼き') }),
    );
    await user.click(await screen.findByRole('switch', { name: TEXTS.products.allergenToggle }));
    await user.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(2));
    const body = calls.filter((c) => c.method === 'PATCH')[1]?.body;
    expect(body).toMatchObject({ clearAllergens: true });
    expect(body).not.toHaveProperty('allergens');
  });
});
