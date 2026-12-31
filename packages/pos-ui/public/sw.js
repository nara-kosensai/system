/*
 * 店舗側（レジ・キッチン・管理）の Service Worker（21-FR-80）。scope は /。
 * 殻（index.html と /assets/）だけをキャッシュし、API（/api/）・来場者の画面（/m/）・ログインは一切キャッシュしない
 * （個人の情報・注文の情報を端末に残さない）。
 */
const CACHE = 'pos-staff-shell-v1';
const SHELL = ['/index.html'];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((key) => key.startsWith('pos-staff-') && key !== CACHE)
            .map((key) => caches.delete(key)),
        ),
      ),
  );
});

function isNeverCached(url) {
  return (
    url.pathname.startsWith('/api/') ||
    url.pathname.startsWith('/m/') ||
    url.pathname.startsWith('/backchannel-logout')
  );
}

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || isNeverCached(url)) return;

  if (req.mode === 'navigate') {
    // 画面の遷移は、通信できれば新しい殻を読み、できなければキャッシュの殻を出す
    event.respondWith(
      fetch(req).catch(() => caches.match('/index.html').then((hit) => hit || Response.error())),
    );
    return;
  }
  if (url.pathname.startsWith('/assets/')) {
    // ビルドの成果物は名前に版が入っているので、キャッシュを先に使う
    event.respondWith(
      caches.match(req).then((hit) => {
        if (hit) return hit;
        return fetch(req).then((res) => {
          if (res.ok) caches.open(CACHE).then((cache) => cache.put(req, res.clone()));
          return res;
        });
      }),
    );
  }
});
