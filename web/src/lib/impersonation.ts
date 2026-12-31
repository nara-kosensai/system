import { useSyncExternalStore } from 'react';
import type { Me } from '@/api';

// 代理操作（管理者が人として操作する）。どの画面でも、代理操作の間は帯を出すための印を持つ。

/** 代理操作の印。相手（操作される人）と、元の管理者 */
export type Impersonation = { name: string; by: { id: string; name: string } };

let current: Impersonation | null = null;
const listeners = new Set<() => void>();

/** /api/me の応答から印を決める（代理操作のときだけ入る） */
export function setSession(me: Me | null) {
  const next: Impersonation | null = me?.impersonator
    ? { name: me.name, by: me.impersonator }
    : null;
  if (
    next === current ||
    (next !== null &&
      current !== null &&
      next.name === current.name &&
      next.by.id === current.by.id &&
      next.by.name === current.by.name)
  )
    return;
  current = next;
  listeners.forEach((l) => l());
}

/** 代理操作の印（代理操作のとき以外は null） */
export function useImpersonation(): Impersonation | null {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => current,
    () => null,
  );
}

const CHANNEL = 'hr:impersonation';
/** このタブの印。自分の知らせで自分を読み込み直すと、切り替えたあとの画面の移動が止まるので、見分ける */
const TAB = Math.random().toString(36).slice(2);

/** ほかのタブに、代理操作が始まった・終わったことを知らせる（BroadcastChannel がない環境では何もしない） */
export function tellOtherTabs() {
  if (typeof BroadcastChannel === 'undefined') return;
  const ch = new BroadcastChannel(CHANNEL);
  ch.postMessage(TAB);
  ch.close();
}

/** ほかのタブの変化を受けたら onChange を呼ぶ。返り値で止める */
export function watchOtherTabs(onChange: () => void): () => void {
  if (typeof BroadcastChannel === 'undefined') return () => undefined;
  const ch = new BroadcastChannel(CHANNEL);
  ch.onmessage = (e: MessageEvent<unknown>) => {
    if (e.data !== TAB) onChange();
  };
  return () => ch.close();
}
