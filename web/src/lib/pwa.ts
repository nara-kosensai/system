import { toast } from '@kosensai/ui';
import { registerSW } from 'virtual:pwa-register';
import { TEXTS } from './texts';

const T = TEXTS.pwa;

/** 開いたままの画面で、新しい版を確認する間隔 */
const CHECK_INTERVAL_MS = 10 * 60 * 1000;

/** Service Worker を登録する。新しい版が見つかったら、更新を促すお知らせを出す */
export function setupPwa() {
  if (!import.meta.env.PROD) return;
  let registration: ServiceWorkerRegistration | undefined;
  let shown: string | undefined;

  const reload = () => {
    const waiting = registration?.waiting;
    // 初めて開いた画面では、新しい版が待たずに有効になっている。読み込み直すだけでよい
    if (!waiting) return window.location.reload();
    waiting.addEventListener('statechange', () => {
      if (waiting.state === 'activated') window.location.reload();
    });
    void update(true);
  };

  const update = registerSW({
    onNeedRefresh() {
      // 開いている間に何度も更新されても、お知らせは1つだけにする
      if (shown) toast.dismiss(shown);
      shown = toast(T.updateAvailableToast, {
        duration: 0,
        action: { label: T.pwaReloadButton, onClick: reload },
      });
    },
    onRegisteredSW(_url, r) {
      registration = r;
      const check = () => {
        // 圏外などで確認できないときは、次の機会に確認する
        if (document.visibilityState === 'visible') r?.update().catch(() => {});
      };
      // ホーム画面のアプリは、裏から戻してもページを読み込み直さない。画面に戻るたびに新しい版を確認する
      document.addEventListener('visibilitychange', check);
      // 前面で開いたままの画面（PC・受付の端末など）のために、時間でも確認する
      window.setInterval(check, CHECK_INTERVAL_MS);
    },
  });
}
