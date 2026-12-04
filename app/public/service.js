// The site's service worker (19.89). It used to answer every request
// itself (from an empty cache, else the network), which gave nothing and
// could keep an old page alive after an update on some phones. It now
// takes no requests: it only clears what earlier versions may have cached
// and takes over at once, so pages always come from the server.
self.addEventListener('install', function () {
  self.skipWaiting();
});

self.addEventListener('activate', function (event) {
  event.waitUntil(
    caches.keys()
      .then(function (keys) {
        return Promise.all(keys.map(function (key) { return caches.delete(key); }));
      })
      .then(function () { return self.clients.claim(); })
  );
});
