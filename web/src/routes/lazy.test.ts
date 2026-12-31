import { describe, expect, it } from 'vitest';
import { lazyRoute, routeNames } from './lazy';

// 名前と画面の export が食い違うと、型の検査は通るのに画面が真っ白になる
describe('遅延読み込みの画面', () => {
  // マップ（MapLibre）は WebGL が要るので、ここでは読み込まない
  it.each(routeNames.filter((n) => n !== 'MapView'))(
    '%s の名前で画面が取れる',
    async (name) => {
      const { Component } = await lazyRoute(name)();
      expect(Component).toBeTypeOf('function');
    },
    30_000,
  );
});
