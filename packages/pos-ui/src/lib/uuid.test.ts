import { describe, expect, it } from 'vitest';
import { uuidv7 } from './uuid';

describe('uuidv7', () => {
  it('UUID v7 の形（版 7・バリアント 10xx）で作る', () => {
    const id = uuidv7(1_800_000_000_000);
    expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  });

  it('時刻の順に並ぶ（先頭の 48 ビットが時刻）', () => {
    const earlier = uuidv7(1_800_000_000_000);
    const later = uuidv7(1_800_000_001_000);
    expect(earlier.slice(0, 13) < later.slice(0, 13)).toBe(true);
  });

  it('乱数の部分は呼び出しごとに変わる', () => {
    const a = uuidv7(1_800_000_000_000, (b) => b.fill(1));
    const b = uuidv7(1_800_000_000_000, (x) => x.fill(2));
    expect(a).not.toBe(b);
  });
});
