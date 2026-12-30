// 通知（Web Push）を受け取る Service Worker。中身は server の push.go の notification。
// 画面のファイルはキャッシュしない（サーバーにつながらなければ使えないアプリなので、古い画面が残る害のほうが大きい）

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('push', (event) => {
  const { title, body, url, tag, icon } = event.data.json();
  event.waitUntil(self.registration.showNotification(title, { body, tag, icon, data: { url } }));
});

const open = async (path) => {
  const url = new URL(path, self.location.origin).href;
  const windows = await self.clients.matchAll({ type: 'window' });
  // 視聴中のページは移動させず、同じページが開いていれば前に出す
  const same = windows.find((client) => client.url === url);
  if (same) return same.focus();
  return self.clients.openWindow(url);
};

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(open(event.notification.data?.url ?? '/'));
});
