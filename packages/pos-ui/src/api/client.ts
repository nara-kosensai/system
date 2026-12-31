/**
 * POS の API の型つきのクライアント（openapi-fetch。型は services/system/api/openapi.yaml から
 * `pnpm --filter @kosensai/pos-ui gen:api` で作る schema.ts）。
 * 同じ origin（pos.nara-kosensai.com）の /api/v1 に送る。Cookie は同じ origin のものだけ送られる。
 * 書き込みは同じ origin の fetch なので、ブラウザが付ける Origin で検査される（CSRF の対策）。
 */
import createClient, { type Middleware } from 'openapi-fetch';
import type { components, paths } from './schema';
import { loginPageHref, reauthHref } from '../lib/nextPath';

export type Schemas = components['schemas'];
export type Shop = Schemas['PosShop'];
export type ShopStatus = Schemas['PosShopStatus'];
export type Lock = Schemas['PosLock'];
export type Role = Schemas['PosRole'];
export type Member = Schemas['PosMember'];
export type Category = Schemas['PosCategory'];
export type Product = Schemas['PosProduct'];
export type Catalog = Schemas['PosCatalog'];
export type StockLog = Schemas['PosStockLog'];
export type Order = Schemas['PosOrder'];
export type OrderItem = Schemas['PosOrderItem'];
export type OrderEvent = Schemas['PosOrderEvent'];
export type OrderStatus = Schemas['PosOrder']['kitchenStatus'];
export type Device = Schemas['PosDevice'];
export type DeviceSelf = Schemas['PosDeviceSelf'];
export type DevicePurpose = Schemas['PosDevice']['purpose'];
export type DailySales = Schemas['PosDailySales'];
export type DaySales = Schemas['PosDaySales'];
export type ShopSummary = Schemas['PosShopSummary'];
export type PublicMenu = Schemas['PosPublicMenu'];
export type PublicOrder = Schemas['PosPublicOrder'];
export type PosMe = Schemas['PosMe'];
export type MemberCandidate = Schemas['PosMemberCandidate'];
export type Notice = Schemas['PosNotice'];
export type Board = { shopName: string; preparing: number[]; ready: number[] };

/**
 * 端末の Cookie で動いている画面か。true のとき、401 はログインへ送らず画面に「端末が使えません」を出す
 * （共用端末は Kosensai ID のログインを持たない。21-FR-94）。shell が起動時に決めてから API を呼ぶ。
 */
export const session = { deviceMode: false };

/**
 * ログインなしで開く画面（来場者の /m/、共用端末の登録の /device、店舗側のログインの /login）。ここでは 401 でログインへ送らない。
 */
export function isPublicPath(pathname: string): boolean {
  return (
    pathname === '/login' ||
    pathname === '/device' ||
    pathname.startsWith('/device/') ||
    pathname.startsWith('/m/')
  );
}

/**
 * 401 を受けたとき、ログインへ送る先（今の画面に戻る）を決める。送らないときは null。
 * 端末の画面・来場者の画面では送らない。ログインは店舗側のログインの画面（/login。FedCM を試し、別の入口を残す）。
 * WWW-Authenticate が StepUp のときは、ログインし直すのではなく再認証（2要素）へ送る（21-FR-92）。
 * 戻ったあと、操作はもう一度押してもらう（入力は引き継がない）。
 */
export function loginRedirectTarget(
  status: number,
  challenge: string | null,
  pathname: string,
  search: string,
  deviceMode: boolean,
): string | null {
  if (status !== 401 || deviceMode || isPublicPath(pathname)) return null;
  const here = pathname + search;
  return (challenge ?? '').startsWith('StepUp') ? reauthHref(here) : loginPageHref(here);
}

// 同じ画面で並んだ複数の要求が 401 になっても、ログインへの移動は1回だけにする（移動の途中で別の移動が打ち切られないように）
let leaving = false;
const loginRedirect: Middleware = {
  onResponse({ response }) {
    if (leaving) return undefined;
    const target = loginRedirectTarget(
      response.status,
      response.headers.get('WWW-Authenticate'),
      window.location.pathname,
      window.location.search,
      session.deviceMode,
    );
    if (target !== null) {
      leaving = true;
      window.location.assign(target);
    }
    return undefined;
  },
};

// fetch は呼び出しのたびに解決する（テストで差し替えられるように）
// 同じ origin の /api/v1（Request を作るため、絶対の URL にする）
const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost';
export const api = createClient<paths>({
  baseUrl: `${origin}/api/v1`,
  credentials: 'same-origin',
  fetch: (request) => globalThis.fetch(request),
});
api.use(loginRedirect);

/** サーバーの応答のエラー（RFC 9457 の problem。problem は type の末尾: pos-sold-out など） */
export class ApiFailure extends Error {
  constructor(
    public readonly status: number,
    public readonly problem: string,
    message: string,
  ) {
    super(message);
  }
}

/** 通信そのものが失敗した（電波・サーバーに届かない） */
export class NetworkError extends Error {}

export function isNetworkError(e: unknown): boolean {
  return e instanceof NetworkError;
}

type Result = { data?: unknown; error?: unknown; response: Response };

/** openapi-fetch の結果を、値か ApiFailure（応答のエラー）・NetworkError（通信の失敗）にする */
export async function call<T>(request: Promise<Result>): Promise<T> {
  let result: Result;
  try {
    result = await request;
  } catch (e) {
    throw new NetworkError(e instanceof Error ? e.message : 'network error');
  }
  const { data, error, response } = result;
  if (!response.ok || error !== undefined) {
    throw new ApiFailure(response.status, problemOf(error), response.statusText || 'error');
  }
  return data as T;
}

function problemOf(error: unknown): string {
  if (error && typeof error === 'object' && 'type' in error && typeof error.type === 'string') {
    return error.type.split('/').pop() ?? '';
  }
  return '';
}
