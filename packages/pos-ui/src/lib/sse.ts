/**
 * Server-Sent Events の購読（EventSource の薄い包み）。名前つきの通知（event:）を、JSON の data として渡す。
 * 再接続は EventSource が行い（Last-Event-ID で取りこぼしを埋める。21-NFR-02）、ここでは扱わない。
 * 壊れた data は無視する（通知の形が変わっても画面を止めない）。
 * 型は呼び出し側が決める（E: event 名 → data の型。api/events.ts の PosShopEvents など）。
 */
export type SseHandlers<E> = { [K in keyof E]?: (data: E[K]) => void };

export type EventSourceLike = {
  addEventListener(type: string, listener: (ev: MessageEvent) => void): void;
  close(): void;
  onerror: ((ev: Event) => void) | null;
  onopen: ((ev: Event) => void) | null;
};

export type EventSourceCtor = new (url: string) => EventSourceLike;

export function subscribe<E>(
  url: string,
  handlers: SseHandlers<E>,
  options: { onOpen?: () => void; onError?: () => void; EventSourceImpl?: EventSourceCtor } = {},
): () => void {
  const Impl: EventSourceCtor = options.EventSourceImpl ?? globalThis.EventSource;
  const source = new Impl(url);
  for (const name of Object.keys(handlers) as (keyof E & string)[]) {
    const handler = handlers[name] as ((data: unknown) => void) | undefined;
    if (!handler) continue;
    source.addEventListener(name, (ev) => {
      let data: unknown;
      try {
        data = ev.data ? JSON.parse(String(ev.data)) : undefined;
      } catch {
        return;
      }
      handler(data);
    });
  }
  source.onopen = () => options.onOpen?.();
  source.onerror = () => options.onError?.();
  return () => source.close();
}
