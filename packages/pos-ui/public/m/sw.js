/*
 * 来場者の画面（/m/）の Service Worker（21-FR-81）。scope は /m/。店舗側の殻は読み込まない。
 * 殻（/m/ と index.html）と /assets/ だけをキャッシュし、API・注文の情報はキャッシュしない。
 * Web Push: できあがりの通知（本文は店名と番号。サーバーが title・body を送る）。
 */
const CACHE = 'pos-m-shell-v1';
const SHELL = ['/m/', '/m/index.html'];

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
            .filter((key) => key.startsWith('pos-m-') && key !== CACHE)
            .map((key) => caches.delete(key)),
        ),
      ),
  );
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith('/api/')) return;

  if (req.mode === 'navigate' && url.pathname.startsWith('/m/')) {
    event.respondWith(
      fetch(req).catch(() => caches.match('/m/index.html').then((hit) => hit || Response.error())),
    );
    return;
  }
  if (url.pathname.startsWith('/assets/')) {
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

self.addEventListener('push', (event) => {
  let data;
  try {
    data = event.data ? event.data.json() : {};
  } catch {
    data = { body: event.data ? event.data.text() : '' };
  }
  event.waitUntil(
    self.registration.showNotification(String(data.title || '模擬店'), {
      body: String(data.body || 'できあがりました'),
      tag: 'pos-ready',
      icon: '/icon-192.png',
      data: { url: '/m/orders' },
    }),
  );
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  // 通知からは、自分の注文の画面を開く（外のサイトへは飛ばさない）
  event.waitUntil(self.clients.openWindow('/m/orders'));
});
