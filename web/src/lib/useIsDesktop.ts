import { useSyncExternalStore } from 'react';

const QUERY = '(min-width: 1024px)';
const query = () => (typeof window.matchMedia === 'function' ? window.matchMedia(QUERY) : null);
const subscribe = (onChange: () => void) => {
  const q = query();
  q?.addEventListener('change', onChange);
  return () => q?.removeEventListener('change', onChange);
};

/** サイドバーの出る幅（lg）か。表と一覧のように、作りそのものを替える画面だけで使う（ほかは CSS で切り替える） */
export const useIsDesktop = () => useSyncExternalStore(subscribe, () => query()?.matches ?? true);
