/**
 * SSE の通知の型（services/system/api/openapi.yaml の streamPosShopEvents・streamPosEvents・streamPosPublicOrder）。
 * 名前（event:）と data の形は、生成された schema.ts の PosEvent* をそのまま使う（手で書いた形を持たない）。
 */
import type { components } from './schema';

type Schemas = components['schemas'];

/** 店舗（と全店舗）の通知。/pos/shops/{shopId}/events と /pos/events */
export type PosShopEvents = {
  ready: Schemas['PosEventReady'];
  order: Schemas['PosEventOrder'];
  product: Schemas['PosEventProduct'];
  catalog: Schemas['PosEventCatalog'];
  shop: Schemas['PosEventShop'];
  resync: Schemas['PosEventResync'];
};

/** 来場者の注文の進み。/pos/public/orders/{token}/events は event order だけで、data は注文そのもの */
export type PosPublicOrderEvents = {
  order: Schemas['PosPublicOrder'];
};
