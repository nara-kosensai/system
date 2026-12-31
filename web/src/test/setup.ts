import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterEach } from 'vitest';

afterEach(() => cleanup());

// findBy…・waitFor の待ちの上限。既定の 1 秒では、make ci で型検査やビルドと同時に流れたときに
// 描画が間に合わず、単独では通る試験が落ちる。条件を満たせばすぐ進むので、通る試験は遅くならない
configure({ asyncUtilTimeout: 5_000 });

// jsdom に無いブラウザ機能
/* eslint-disable @typescript-eslint/unbound-method */
if (typeof window !== 'undefined') {
  // react-router が作る Request に jsdom の AbortSignal を渡すと、Node の Request が拒否する。
  // 画面のテストでは中断を使わないので、signal を外して渡す
  const NodeRequest = globalThis.Request;
  globalThis.Request = class extends NodeRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      if (init?.signal) {
        const rest = { ...init };
        delete rest.signal;
        super(input, rest);
      } else super(input, init);
    }
  };

  window.HTMLElement.prototype.scrollIntoView ??= () => {};
  window.HTMLElement.prototype.hasPointerCapture ??= () => false;
  window.HTMLElement.prototype.setPointerCapture ??= () => {};
  window.HTMLElement.prototype.releasePointerCapture ??= () => {};
  window.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
  window.matchMedia ??= ((q: string) => ({
    matches: false,
    media: q,
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
    onchange: null,
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}
