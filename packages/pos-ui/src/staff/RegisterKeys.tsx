import { useEffect } from 'react';

/** 商品の番号キー（1〜9、10番目は 0）。11番目からは null（分類のタブで絞ると番号が付く） */
export function keyFor(index: number): string | null {
  if (index < 9) return String(index + 1);
  return index === 9 ? '0' : null;
}

/**
 * レジのキーボード操作（21-FR-27）。番号キーで商品を1つ足し、Shift を押しながらで1つ減らし、Enter で確定する。
 * 入力欄やボタンの上の Enter は、その部品の動きのままにする（二重に動かさない）。
 */
export function RegisterKeys({
  onDigit,
  onEnter,
}: {
  onDigit: (index: number, delta: 1 | -1) => void;
  onEnter: () => void;
}) {
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if (e.repeat || e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented)
        return;
      const target = e.target instanceof Element ? e.target : null;
      if (target?.closest('input, textarea, select, [contenteditable="true"], [role="dialog"]'))
        return;
      if (e.key === 'Enter') {
        if (!target?.closest('button, a, [role="tab"]')) onEnter();
        return;
      }
      // Shift で文字が変わる（1 → !）ので、数字の列はキーの位置で見る。テンキーは NumLock が要るので文字で見る
      const digit = /^Digit(\d)$/.exec(e.code)?.[1] ?? (/^\d$/.test(e.key) ? e.key : undefined);
      if (digit === undefined) return;
      e.preventDefault();
      // 続けて Enter で確定できるように、前に押したボタンからフォーカスを外す
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
      onDigit(digit === '0' ? 9 : Number(digit) - 1, e.shiftKey ? -1 : 1);
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [onDigit, onEnter]);
  return null;
}
