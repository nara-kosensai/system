import { useSyncExternalStore } from 'react';

/** 外観の選択。system は端末の設定に合わせる（既定） */
export type Theme = 'light' | 'dark' | 'system';

/** 保存の鍵。public/theme.js が同じ鍵を読む（判定のロジックは theme.js だけに置く） */
const KEY = 'hr:theme';
/** 同じタブで切り替えたことを theme.js と画面に知らせる（detail が選択値） */
const EVENT = 'hr:theme';

/** 保存できないとき（プライベート閲覧など）でも、このタブの間は選んだ値を使う */
let current: Theme | undefined;

const isTheme = (v: string | null): v is Theme => v === 'light' || v === 'dark' || v === 'system';

export function getTheme(): Theme {
  if (current) return current;
  try {
    const v = window.localStorage.getItem(KEY);
    return isTheme(v) ? v : 'system';
  } catch {
    return 'system';
  }
}

export function setTheme(t: Theme): void {
  current = t;
  try {
    if (t === 'system') window.localStorage.removeItem(KEY);
    else window.localStorage.setItem(KEY, t);
  } catch {
    // 保存できない環境では、このタブの表示だけ切り替える
  }
  window.dispatchEvent(new CustomEvent<Theme>(EVENT, { detail: t }));
}

function subscribe(onChange: () => void) {
  // 別のタブで変わったときは、そのタブの値に合わせる
  const onStorage = (e: StorageEvent) => {
    if (e.key !== KEY && e.key !== null) return;
    current = undefined;
    onChange();
  };
  window.addEventListener('storage', onStorage);
  window.addEventListener(EVENT, onChange);
  return () => {
    window.removeEventListener('storage', onStorage);
    window.removeEventListener(EVENT, onChange);
  };
}

/** 現在の外観の選択。切り替えと別タブの変更に追従する */
export const useTheme = (): Theme => useSyncExternalStore(subscribe, getTheme, () => 'system');
