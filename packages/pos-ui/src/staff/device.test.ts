import { describe, expect, it } from 'vitest';
import { allowedSubpath, purposeHome } from './device';

const shop = { id: 's1', code: 'c', name: 'n' };

describe('端末の用途', () => {
  it('用途ごとの最初の画面と、使ってよい画面を決める', () => {
    expect(purposeHome({ purpose: 'register', shop })).toBe('/shops/s1');
    expect(purposeHome({ purpose: 'kitchen', shop })).toBe('/shops/s1/kitchen');
    expect(purposeHome({ purpose: 'display', shop })).toBe('/shops/s1/display');
    expect(allowedSubpath('register')).toBe('');
    expect(allowedSubpath('display')).toBe('/display');
  });
});
