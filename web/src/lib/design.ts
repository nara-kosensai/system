import { useSyncExternalStore } from 'react';

/** 画面のデザイン。current は左のサイドバー（既定）、new は上のメニュー */
export type Design = 'current' | 'new';

const KEY = 'hr:design';
const listeners = new Set<() => void>();
/** 保存できないとき（プライベート閲覧など）でも、このタブの間は選んだ値を使う */
let chosen: Design | undefined;

export function getDesign(): Design {
  if (chosen) return chosen;
  try {
    return window.localStorage.getItem(KEY) === 'new' ? 'new' : 'current';
  } catch {
    return 'current';
  }
}

/** デザインを選ぶ（端末ごとに覚える） */
export function setDesign(d: Design): void {
  chosen = d;
  try {
    if (d === 'current') window.localStorage.removeItem(KEY);
    else window.localStorage.setItem(KEY, d);
  } catch {
    // 保存できない環境では、このタブの表示だけ切り替える
  }
  for (const l of listeners) l();
}

function subscribe(onChange: () => void) {
  // 別のタブで変わったときは、そのタブの値に合わせる
  const onStorage = (e: StorageEvent) => {
    if (e.key !== KEY && e.key !== null) return;
    chosen = undefined;
    onChange();
  };
  listeners.add(onChange);
  window.addEventListener('storage', onStorage);
  return () => {
    listeners.delete(onChange);
    window.removeEventListener('storage', onStorage);
  };
}

/** 今のデザイン。切り替えと別タブの変更に追従する */
export const useDesign = (): Design => useSyncExternalStore(subscribe, getDesign, () => 'current');
