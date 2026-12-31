import { createContext, useContext } from 'react';
import type { Shop } from '../api/client';

export type ShopCtx = {
  shop: Shop;
  reload: () => void;
  setShop: (next: Shop | ((prev: Shop | undefined) => Shop)) => void;
};

export const ShopContext = createContext<ShopCtx | null>(null);

export function useShopContext(): ShopCtx {
  const ctx = useContext(ShopContext);
  if (!ctx) throw new Error('useShopContext は ShopLayout の中で使う');
  return ctx;
}
