import { useEffect } from 'react';

/**
 * 画面を消さない（Screen Wake Lock。21-FR-80）。使えないブラウザでは何もしない。
 * 画面を戻ってきたときは取り直す（ブラウザは離れると解除するため）。
 */
export function useScreenWakeLock(enabled = true): void {
  useEffect(() => {
    if (!enabled || !('wakeLock' in navigator)) return;
    let sentinel: WakeLockSentinel | null = null;
    let active = true;
    const acquire = () => {
      if (!active || document.visibilityState !== 'visible') return;
      navigator.wakeLock
        .request('screen')
        .then((s) => {
          if (active) sentinel = s;
          else void s.release();
        })
        .catch(() => {
          // 許可されなかった（バッテリーの節約など）。そのまま使う
        });
    };
    acquire();
    document.addEventListener('visibilitychange', acquire);
    return () => {
      active = false;
      document.removeEventListener('visibilitychange', acquire);
      void sentinel?.release();
    };
  }, [enabled]);
}
