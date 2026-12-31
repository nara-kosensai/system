import { describe, expect, it } from 'vitest';
import { allergenLabel, allergenText, recommendedAllergens, requiredAllergens } from './allergens';
import { TEXTS } from './texts';

describe('アレルゲンの表示', () => {
  it('未登録と該当なしを、別の言葉で出す', () => {
    // 「未登録」と「該当なし」の取り違えは安全に関わるので、この2つは TEXTS を使わず、文を直接確かめる
    expect(allergenText(undefined)).toContain('未登録');
    expect(allergenText([])).toContain('該当なし');
    expect(allergenText(['wheat', 'egg'])).toBe(TEXTS.allergen.list('小麦・卵'));
  });

  it('特定原材料9品目と準ずるもの20品目で、すべての品目を分ける', () => {
    expect(requiredAllergens).toHaveLength(9);
    expect(recommendedAllergens).toHaveLength(20);
    expect(Object.keys(allergenLabel)).toHaveLength(29);
  });
});
