// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { KitchenPage } from './Kitchen';
import { ShopContext } from '../shopContext';
import { installFetch, json } from '../../test/fakes';
import { TEXTS } from '../../lib/texts';

const { playChimeMock } = vi.hoisted(() => ({ playChimeMock: vi.fn() }));
vi.mock('../../lib/sound', () => ({
  playChime: () => {
    playChimeMock();
  },
}));

/** 通知（SSE）を手で送れる EventSource */
class FakeEventSource {
  static instances: FakeEventSource[] = [];
  listeners = new Map<string, ((ev: MessageEvent) => void)[]>();
  closed = false;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  constructor(public url: string) {
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, fn: (ev: MessageEvent) => void) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), fn]);
  }
  close() {
    this.closed = true;
  }
  send(type: string, data: unknown) {
    for (const fn of this.listeners.get(type) ?? [])
      fn({ data: JSON.stringify(data) } as MessageEvent);
  }
}

const shop = {
  id: 's1',
  code: 'tako',
  name: 'たこ焼き店',
  status: 'open',
  mobileEnabled: true,
  locked: [],
  version: 1,
  myRole: 'staff',
  settings: { autoServeNoKitchen: false },
} as const;

function order(id: string, number: number, status: 'received' | 'cooking' | 'ready' = 'received') {
  return {
    id,
    businessDay: '2026-12-22',
    number,
    source: 'register',
    kitchenStatus: status,
    total: 400,
    items: [
      {
        id: `${id}-i`,
        line: 1,
        productId: 'p1',
        name: 'たこ焼き',
        unitPrice: 400,
        qty: 1,
        needsKitchen: true,
      },
    ],
    createdAt: '2026-12-22T03:00:00Z',
  };
}

describe('キッチン（KitchenPage）の通知', () => {
  let orders: ReturnType<typeof order>[];
  beforeEach(() => {
    playChimeMock.mockClear();
    FakeEventSource.instances = [];
    orders = [order('o1', 1)];
    vi.stubGlobal('EventSource', FakeEventSource);
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  function renderKitchen() {
    return render(
      <MemoryRouter>
        <ShopContext.Provider
          value={{ shop: shop as never, reload: () => undefined, setShop: () => undefined }}
        >
          <KitchenPage />
        </ShopContext.Provider>
      </MemoryRouter>,
    );
  }

  it('最初の注文を出し、SSE の通知で一覧を取り直す（新しい注文は音と知らせ）', async () => {
    const { calls } = installFetch([
      { method: 'GET', path: /\/orders$/, respond: () => json({ items: orders }) },
    ]);
    localStorage.setItem('pos-kitchen-sound', '1');
    renderKitchen();
    expect(await screen.findByText('1')).toBeInTheDocument();
    expect(FakeEventSource.instances[0]?.url).toBe('/api/v1/pos/shops/s1/events');

    orders = [order('o1', 1), order('o2', 2)];
    act(() => {
      FakeEventSource.instances[0]?.send('order', {
        id: 'o2',
        number: 2,
        kitchen: 'received',
        source: 'register',
      });
    });
    expect(await screen.findByText('2')).toBeInTheDocument();
    expect(playChimeMock).toHaveBeenCalledTimes(1);
    expect(calls.filter((c) => c.url.includes('/orders')).length).toBeGreaterThanOrEqual(2);
  });

  it('既に見た注文の状態変更（調理中など）では音を鳴らさない', async () => {
    installFetch([{ method: 'GET', path: /\/orders$/, respond: () => json({ items: orders }) }]);
    localStorage.setItem('pos-kitchen-sound', '1');
    renderKitchen();
    await screen.findByText('1');
    act(() => {
      FakeEventSource.instances[0]?.send('order', {
        id: 'o1',
        number: 1,
        kitchen: 'cooking',
        source: 'register',
      });
    });
    await waitFor(() => expect(playChimeMock).not.toHaveBeenCalled());
  });

  it('済みは状態で絞って読み、「もっと見る」で続きを足す（21-FR-43）', async () => {
    const { calls } = installFetch([
      {
        method: 'GET',
        path: /\/orders$/,
        respond: ({ url }) => {
          if (url.searchParams.get('view') === 'kitchen') return json({ items: orders });
          return url.searchParams.get('before') === '5'
            ? json({ items: [{ ...order('o4', 4), kitchenStatus: 'served' }] })
            : json({ items: [{ ...order('o5', 5), kitchenStatus: 'served' }], nextBefore: 5 });
        },
      },
    ]);
    renderKitchen();
    await screen.findByText('1');
    const user = userEvent.setup();
    await user.click(screen.getByRole('tab', { name: TEXTS.kitchen.servedTab }));
    expect(await screen.findByText('5')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: TEXTS.kitchen.more }));
    expect(await screen.findByText('4')).toBeInTheDocument();
    expect(screen.getByText('5')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: TEXTS.kitchen.more })).toBeNull();
    expect(
      calls
        .filter((c) => c.url.includes('view=history'))
        .every((c) => c.url.includes('status=served')),
    ).toBe(true);
  });

  it('音をオフにしていれば、新しい注文でも鳴らさない', async () => {
    installFetch([{ method: 'GET', path: /\/orders$/, respond: () => json({ items: orders }) }]);
    localStorage.setItem('pos-kitchen-sound', '0');
    renderKitchen();
    await screen.findByText('1');
    act(() => {
      FakeEventSource.instances[0]?.send('order', {
        id: 'o9',
        number: 9,
        kitchen: 'received',
        source: 'mobile',
      });
    });
    await waitFor(() => expect(FakeEventSource.instances[0]?.closed).toBe(false));
    expect(playChimeMock).not.toHaveBeenCalled();
  });
});
