import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';

/** class 名を結合し、Tailwind の衝突（p-2 と p-4 など）を後ろの指定で解決する */
export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}

/**
 * フォーカスの輪郭（キーボード操作のとき）。コンポーネントの共通の class。
 * 標準の outline を使い、ハイコントラストモードでも見えるようにする。
 */
export const focusVisibleRing =
  'outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring';

/** 無効の見た目（charcoal の disabled の考え方。文字は不透明度を下げる） */
export const disabledStyle = 'disabled:pointer-events-none disabled:opacity-50';
