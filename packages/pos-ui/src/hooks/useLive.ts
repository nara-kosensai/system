import { useEffect, useRef, useState } from 'react';
import { subscribe, type SseHandlers } from '../lib/sse';

/**
 * 店舗（または全店舗）の通知の購読（SSE）。E は event 名 → data の型（api/events.ts）。
 * 購読する event 名は、最初の購読のときの handlers のキー。ハンドラーは最新のものを使う（購読し直さない）。
 * 接続の状態（online）を返すので、切れているときは画面に出せる。url が null のときは購読しない。
 */
export function useLive<E>(url: string | null, handlers: SseHandlers<E>): { online: boolean } {
  const [online, setOnline] = useState(false);
  const handlersRef = useRef(handlers);
  useEffect(() => {
    handlersRef.current = handlers;
  });

  useEffect(() => {
    if (!url) return;
    // 名前ごとに、今のハンドラーを呼ぶ薄い関数を渡す（購読し直さなくても最新の値を使える）
    const forward: Record<string, (data: unknown) => void> = {};
    for (const name of Object.keys(handlersRef.current)) {
      forward[name] = (data) =>
        (handlersRef.current as unknown as Record<string, ((d: unknown) => void) | undefined>)[
          name
        ]?.(data);
    }
    return subscribe<Record<string, unknown>>(url, forward, {
      onOpen: () => setOnline(true),
      onError: () => setOnline(false),
    });
  }, [url]);

  return { online };
}
