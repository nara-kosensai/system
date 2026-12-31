import type { Schemas } from '../api/client';
import { TEXTS } from './texts';

export type Allergen = Schemas['PosAllergen'];

/** 特定原材料（表示の義務。2026-04-01 からカシューナッツを含む9品目） */
export const requiredAllergens = [
  'shrimp',
  'cashew',
  'crab',
  'walnut',
  'wheat',
  'buckwheat',
  'egg',
  'milk',
  'peanut',
] as const satisfies readonly Allergen[];

export const allergenLabel: Record<Allergen, string> = {
  shrimp: 'えび',
  cashew: 'カシューナッツ',
  crab: 'かに',
  walnut: 'くるみ',
  wheat: '小麦',
  buckwheat: 'そば',
  egg: '卵',
  milk: '乳',
  peanut: '落花生',
  almond: 'アーモンド',
  abalone: 'あわび',
  squid: 'いか',
  salmon_roe: 'いくら',
  orange: 'オレンジ',
  kiwi: 'キウイフルーツ',
  beef: '牛肉',
  sesame: 'ごま',
  salmon: 'さけ',
  mackerel: 'さば',
  soybean: '大豆',
  chicken: '鶏肉',
  banana: 'バナナ',
  pistachio: 'ピスタチオ',
  pork: '豚肉',
  macadamia: 'マカダミアナッツ',
  peach: 'もも',
  yam: 'やまいも',
  apple: 'りんご',
  gelatin: 'ゼラチン',
};

/** 特定原材料に準ずるもの（表示の推奨） */
export const recommendedAllergens = (Object.keys(allergenLabel) as Allergen[]).filter(
  (a) => !(requiredAllergens as readonly Allergen[]).includes(a),
);

/**
 * アレルゲンの表示（21-FR-10）。未登録（undefined）を「なし」と読ませないため、別の言葉にする。
 */
export function allergenText(allergens: readonly Allergen[] | undefined): string {
  if (allergens === undefined) return TEXTS.allergen.unregistered;
  if (allergens.length === 0) return TEXTS.allergen.none;
  return TEXTS.allergen.list(allergens.map((a) => allergenLabel[a] ?? a).join('・'));
}
