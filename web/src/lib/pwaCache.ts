import { clearSnapshots } from '@/lib/offline';

/** ログアウト時に、Service Worker のキャッシュを消す（共用の端末に残さない） */
export async function clearPwaCaches() {
  clearSnapshots();
  try {
    if ('caches' in window) await Promise.all((await caches.keys()).map((k) => caches.delete(k)));
  } catch {
    // キャッシュが使えない環境では何もしない
  }
}
