/**
 * POS の API の呼び出し（型は schema.ts。パスは SPEC-21 §6 の表）。
 * 画面からは、この関数だけを使う（生の fetch を画面に書かない）。
 */
export * from './client';
import type { Allergen } from '../lib/allergens';
import {
  api,
  call,
  type Schemas,
  type OrderStatus,
  type Catalog,
  type Category,
  type Board,
  type DailySales,
  type DaySales,
  type DeviceSelf,
  type Device,
  type Lock,
  type Member,
  type Order,
  type Product,
  type PublicMenu,
  type PublicOrder,
  type Role,
  type Shop,
  type ShopStatus,
  type ShopSummary,
  type StockLog,
} from './client';

export const listShops = () => call<{ items: Shop[] }>(api.GET('/pos/shops')).then((r) => r.items);

export const getShop = (shopId: string) =>
  call<Shop>(api.GET('/pos/shops/{shopId}', { params: { path: { shopId } } }));

export type ShopPatch = {
  name?: string;
  place?: string;
  status?: ShopStatus;
  mobileEnabled?: boolean;
  mobileQueueLimit?: number;
  settings?: { autoServeNoKitchen: boolean };
  locked?: Lock[];
};

export const patchShop = (shopId: string, version: number, body: ShopPatch) =>
  call<Shop>(
    api.PATCH('/pos/shops/{shopId}', {
      params: { path: { shopId }, header: { 'If-Match': String(version) } },
      body,
    }),
  );

export const listMembers = (shopId: string) =>
  call<{ items: Member[] }>(
    api.GET('/pos/shops/{shopId}/members', { params: { path: { shopId } } }),
  ).then((r) => r.items);

export const putMember = (shopId: string, personId: string, role: Role) =>
  call<void>(
    api.PUT('/pos/shops/{shopId}/members/{personId}', {
      params: { path: { shopId, personId } },
      body: { role },
    }),
  );

export const deleteMember = (shopId: string, personId: string) =>
  call<void>(
    api.DELETE('/pos/shops/{shopId}/members/{personId}', {
      params: { path: { shopId, personId } },
    }),
  );

export const getCatalog = (shopId: string) =>
  call<Catalog>(api.GET('/pos/shops/{shopId}/catalog', { params: { path: { shopId } } }));

export const createCategory = (shopId: string, name: string, sort?: number) =>
  call<Category>(
    api.POST('/pos/shops/{shopId}/categories', {
      params: { path: { shopId } },
      body: { name, sort },
    }),
  );

export const updateCategory = (
  shopId: string,
  categoryId: string,
  body: { name?: string; sort?: number },
) =>
  call<Category>(
    api.PATCH('/pos/shops/{shopId}/categories/{categoryId}', {
      params: { path: { shopId, categoryId } },
      body,
    }),
  );

export const deleteCategory = (shopId: string, categoryId: string) =>
  call<void>(
    api.DELETE('/pos/shops/{shopId}/categories/{categoryId}', {
      params: { path: { shopId, categoryId } },
    }),
  );

export type ProductInput = {
  categoryId?: string;
  name?: string;
  price?: number;
  sort?: number;
  needsKitchen?: boolean;
  mobile?: boolean;
  visible?: boolean;
  /** 空の配列は「該当なし」 */
  allergens?: Allergen[];
};

export const createProduct = (
  shopId: string,
  body: ProductInput & { name: string; price: number; stock?: number },
) =>
  call<Product>(api.POST('/pos/shops/{shopId}/products', { params: { path: { shopId } }, body }));

export const updateProduct = (
  shopId: string,
  productId: string,
  version: number,
  body: ProductInput & { counting?: boolean; clearCategory?: boolean; clearAllergens?: boolean },
) =>
  call<Product>(
    api.PATCH('/pos/shops/{shopId}/products/{productId}', {
      params: { path: { shopId, productId }, header: { 'If-Match': String(version) } },
      body,
    }),
  );

/** 並び順を変える（すべての商品の id を、出したい順に送る） */
export const sortProducts = (shopId: string, productIds: string[]) =>
  call<void>(
    api.PUT('/pos/shops/{shopId}/products/order', {
      params: { path: { shopId } },
      body: { productIds },
    }),
  );

export const deleteProduct = (shopId: string, productId: string) =>
  call<void>(
    api.DELETE('/pos/shops/{shopId}/products/{productId}', {
      params: { path: { shopId, productId } },
    }),
  );

export const setSoldOut = (shopId: string, productId: string, soldOut: boolean) =>
  call<Product>(
    api.PUT('/pos/shops/{shopId}/products/{productId}/sold-out', {
      params: { path: { shopId, productId } },
      body: { soldOut },
    }),
  );

export const adjustStock = (
  shopId: string,
  productId: string,
  delta: number,
  reason: 'restock' | 'waste' | 'correct',
) =>
  call<Product>(
    api.POST('/pos/shops/{shopId}/products/{productId}/stock', {
      params: { path: { shopId, productId } },
      body: { delta, reason },
    }),
  );

export const listStockLogs = (shopId: string, productId: string) =>
  call<{ items: StockLog[] }>(
    api.GET('/pos/shops/{shopId}/products/{productId}/stock', {
      params: { path: { shopId, productId } },
    }),
  ).then((r) => r.items);

export const listKitchenOrders = (shopId: string) =>
  call<{ items: Order[] }>(
    api.GET('/pos/shops/{shopId}/orders', {
      params: { path: { shopId }, query: { view: 'kitchen' } },
    }),
  ).then((r) => r.items);

/** 注文の一覧（その日の履歴）。status を渡すと、サーバーで状態を絞る（21-FR-23） */
export const listHistoryOrders = (
  shopId: string,
  opts: { day?: string; before?: number; limit?: number; status?: OrderStatus } = {},
) =>
  call<{ items: Order[]; nextBefore?: number }>(
    api.GET('/pos/shops/{shopId}/orders', {
      params: { path: { shopId }, query: { view: 'history', ...opts } },
    }),
  );

export const getOrder = (shopId: string, orderId: string) =>
  call<{ order: Order; events: { kind: string; actor: string; at: string }[] }>(
    api.GET('/pos/shops/{shopId}/orders/{orderId}', { params: { path: { shopId, orderId } } }),
  );

export type AdvanceTo = 'cooking' | 'ready' | 'served' | 'back';

export const advanceOrder = (shopId: string, orderId: string, to: AdvanceTo) =>
  call<Order>(
    api.POST('/pos/shops/{shopId}/orders/{orderId}/advance', {
      params: { path: { shopId, orderId } },
      body: { to },
    }),
  );

export const markItemDone = (shopId: string, orderId: string, itemId: string, done: boolean) =>
  call<Order>(
    api.PUT('/pos/shops/{shopId}/orders/{orderId}/items/{itemId}/done', {
      params: { path: { shopId, orderId, itemId } },
      body: { done },
    }),
  );

export const cancelOrder = (shopId: string, orderId: string, reason?: string) =>
  call<Order>(
    api.POST('/pos/shops/{shopId}/orders/{orderId}/cancel', {
      params: { path: { shopId, orderId } },
      body: reason ? { reason } : {},
    }),
  );

export const createOrder = (
  shopId: string,
  id: string,
  lines: { productId: string; qty: number }[],
) =>
  call<Order>(
    api.POST('/pos/shops/{shopId}/orders', { params: { path: { shopId } }, body: { id, lines } }),
  );

export const getSales = (shopId: string, day?: string) =>
  call<DailySales>(
    api.GET('/pos/shops/{shopId}/sales', { params: { path: { shopId }, query: { day } } }),
  );

/** CSV のダウンロードの URL（同じ origin。Cookie で認証される） */
export const salesCsvUrl = (shopId: string, from: string, to: string) =>
  `/api/v1/pos/shops/${encodeURIComponent(shopId)}/sales.csv?from=${from}&to=${to}`;

/** 全店舗の営業日ごとの販売の CSV（委員会。21-FR-73）。同じ origin・Cookie で認証される */
export const allSalesCsvUrl = (from: string, to: string) =>
  `/api/v1/pos/sales.csv?from=${from}&to=${to}`;

export type ShopCreate = { code: string; name: string; place?: string; participationId?: string };

/** 店舗を作る（委員会。21-FR-75） */
export const createShop = (body: ShopCreate) => call<Shop>(api.POST('/pos/shops', { body }));

/** 店舗の承認済みの販売届と、その中の品目の配列の一覧（取り込みの画面で選ぶ。21-FR-76） */
export const listSalesNotices = (shopId: string) =>
  call<{ items: Schemas['PosSalesNotice'][] }>(
    api.GET('/pos/shops/{shopId}/sales-notices', { params: { path: { shopId } } }),
  ).then((r) => r.items);

/** 模擬店の参加の候補（店舗を参加に結びつけるとき。委員会。21-FR-75） */
export const listShopParticipations = () =>
  call<{ items: Schemas['PosShopParticipation'][] }>(api.GET('/pos/participations')).then(
    (r) => r.items,
  );

export type SalesNoticeImportInput = {
  requirementId: string;
  field: string;
  nameKey: string;
  priceKey: string;
};

/** 承認済みの販売届の商品と価格を、店舗の商品として取り込む（店長・委員会。21-FR-76） */
export const importSalesNotice = (shopId: string, body: SalesNoticeImportInput) =>
  call<{ created: Product[]; skipped: { name: string; reason: string }[] }>(
    api.POST('/pos/shops/{shopId}/products:import-from-sales-notice', {
      params: { path: { shopId } },
      body,
    }),
  );

export const listDevices = (shopId: string) =>
  call<{ items: Device[] }>(
    api.GET('/pos/shops/{shopId}/devices', { params: { path: { shopId } } }),
  ).then((r) => r.items);

export const createPairing = (
  shopId: string,
  purpose: 'register' | 'kitchen' | 'display' | 'signage',
  name: string,
) =>
  call<{ code: string; expiresAt: string }>(
    api.POST('/pos/shops/{shopId}/devices', {
      params: { path: { shopId } },
      body: { purpose, name },
    }),
  );

export const revokeDevice = (shopId: string, deviceId: string) =>
  call<void>(
    api.DELETE('/pos/shops/{shopId}/devices/{deviceId}', {
      params: { path: { shopId, deviceId } },
    }),
  );

export const getBoard = (shopId: string) =>
  call<Board>(api.GET('/pos/shops/{shopId}/board', { params: { path: { shopId } } }));

export const getOverview = (day?: string) =>
  call<{ day: string; total: number; orders: number; items: ShopSummary[] }>(
    api.GET('/pos/overview', { params: { query: { day } } }),
  );

export const getSalesRange = (from: string, to: string) =>
  call<DaySales[]>(api.GET('/pos/sales', { params: { query: { from, to } } }));

export const getMobileSetting = () => call<{ paused: boolean }>(api.GET('/pos/mobile'));

export const putMobileSetting = (paused: boolean) =>
  call<{ paused: boolean }>(api.PUT('/pos/mobile', { body: { paused } }));

export const cancelStaleOrders = (shopId: string, olderThanMinutes = 30) =>
  call<{ cancelled: number }>(
    api.POST('/pos/shops/{shopId}/orders/cancel-stale', {
      params: { path: { shopId } },
      body: { olderThanMinutes },
    }),
  );

export const getDeviceSelf = () => call<DeviceSelf>(api.GET('/pos/device'));

export const pairDevice = (code: string) =>
  call<DeviceSelf>(api.POST('/pos/devices/pair', { body: { code } }));

export const unpairDevice = () => call<void>(api.DELETE('/pos/device'));

export const getSignage = () =>
  call<{ day: string; items: { productId: string; name: string; qty: number }[] }>(
    api.GET('/pos/device/signage'),
  );

export const getPublicMenu = (code: string) =>
  call<PublicMenu>(api.GET('/pos/public/shops/{code}', { params: { path: { code } } }));

export const createPublicOrder = (
  code: string,
  body: {
    id: string;
    token: string;
    deviceId: string;
    lines: { productId: string; qty: number }[];
  },
) =>
  call<PublicOrder>(
    api.POST('/pos/public/shops/{code}/orders', { params: { path: { code } }, body }),
  );

export const getPublicOrder = (token: string) =>
  call<PublicOrder>(api.GET('/pos/public/orders/{token}', { params: { path: { token } } }));

export const cancelPublicOrder = (token: string) =>
  call<PublicOrder>(api.POST('/pos/public/orders/{token}/cancel', { params: { path: { token } } }));

export const subscribePush = (
  token: string,
  sub: { endpoint: string; keys: { p256dh: string; auth: string } },
) =>
  call<void>(
    api.POST('/pos/public/orders/{token}/push', { params: { path: { token } }, body: sub }),
  );
