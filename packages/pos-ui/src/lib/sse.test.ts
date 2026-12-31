import { describe, expect, it, vi } from 'vitest';
import { subscribe, type EventSourceLike } from './sse';

/** テスト用の EventSource（名前つきの通知を手で送る） */
class FakeEventSource implements EventSourceLike {
  static last: FakeEventSource | null = null;
  listeners = new Map<string, ((ev: MessageEvent) => void)[]>();
  closed = false;
  onerror: ((ev: Event) => void) | null = null;
  onopen: ((ev: Event) => void) | null = null;
  constructor(public url: string) {
    FakeEventSource.last = this;
  }
  addEventListener(type: string, listener: (ev: MessageEvent) => void) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }
  close() {
    this.closed = true;
  }
  emit(type: string, data: string) {
    for (const l of this.listeners.get(type) ?? []) l({ data } as MessageEvent);
  }
}

describe('subscribe（SSE）', () => {
  it('名前つきの通知を JSON にして渡し、閉じると EventSource も閉じる', () => {
    const order = vi.fn();
    const close = subscribe(
      '/api/v1/pos/shops/s/events',
      { order },
      { EventSourceImpl: FakeEventSource },
    );
    const source = FakeEventSource.last!;
    expect(source.url).toBe('/api/v1/pos/shops/s/events');
    source.emit('order', '{"id":"o1","number":3}');
    expect(order).toHaveBeenCalledWith({ id: 'o1', number: 3 });
    close();
    expect(source.closed).toBe(true);
  });

  it('壊れた data は無視し、ハンドラーを呼ばない（画面を止めない）', () => {
    const order = vi.fn();
    subscribe('/x', { order }, { EventSourceImpl: FakeEventSource });
    FakeEventSource.last!.emit('order', '{not json');
    expect(order).not.toHaveBeenCalled();
  });

  it('接続と切断の通知を onOpen / onError に渡す', () => {
    const onOpen = vi.fn();
    const onError = vi.fn();
    subscribe('/x', {}, { EventSourceImpl: FakeEventSource, onOpen, onError });
    const source = FakeEventSource.last!;
    source.onopen?.(new Event('open'));
    source.onerror?.(new Event('error'));
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(onError).toHaveBeenCalledTimes(1);
  });
});
