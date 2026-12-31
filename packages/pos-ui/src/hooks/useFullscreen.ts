import { useEffect, useState } from 'react';

/** 全画面の表示の切り替え（21-FR-43）。使えないブラウザ（iPhone など）では supported が false */
export function useFullscreen() {
  const [active, setActive] = useState(() => Boolean(document.fullscreenElement));
  useEffect(() => {
    const sync = () => setActive(Boolean(document.fullscreenElement));
    document.addEventListener('fullscreenchange', sync);
    return () => document.removeEventListener('fullscreenchange', sync);
  }, []);
  // 断られても（利用者の操作でない・方針で禁止など）、画面はそのまま使える
  const toggle = () =>
    void (
      document.fullscreenElement
        ? document.exitFullscreen()
        : document.documentElement.requestFullscreen()
    ).catch(() => undefined);
  return { supported: Boolean(document.fullscreenEnabled), active, toggle };
}
