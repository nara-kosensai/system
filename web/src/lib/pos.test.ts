import { describe, expect, it } from 'vitest';
import { posShopUrl } from './pos';

describe('模擬店のレジへの入口', () => {
  it('店舗のレジの URL は POS の origin の下にできる（KOS の画面は、ここへのリンクだけを出す）', () => {
    expect(posShopUrl('https://pos.nara-kosensai.com', 'abc-123')).toBe(
      'https://pos.nara-kosensai.com/shops/abc-123',
    );
    expect(posShopUrl('https://pos.nara-kosensai.com/', 'abc')).toBe(
      'https://pos.nara-kosensai.com/shops/abc',
    );
  });

  it('POS が動いていなければ（origin がなければ）リンクは出さない', () => {
    expect(posShopUrl(null, 'abc')).toBeNull();
    expect(posShopUrl(undefined, 'abc')).toBeNull();
    expect(posShopUrl('', 'abc')).toBeNull();
  });

  it('店舗の id は URL の部品としてエスケープする', () => {
    expect(posShopUrl('https://pos.example', 'a/b?c')).toBe('https://pos.example/shops/a%2Fb%3Fc');
  });
});
