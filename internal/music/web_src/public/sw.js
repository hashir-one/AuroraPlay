const CACHE_NAME = 'aurora-music-shell-v2'

self.addEventListener('install', (event) => {
  self.skipWaiting()
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) =>
      cache.addAll([
        './',
        './index.html',
        './favicon.ico',
        './icons/icon-32.png',
        './icons/icon-128.png',
        './icons/icon-192.png',
        './icons/icon-256.png',
      ])
    )
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k)))
    ).then(() => self.clients.claim())
  )
})

self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url)
  // NEVER cache /api/* or cross-origin media requests so multi-profile auth & Range streams stay clean.
  if (url.pathname.includes('/api/') || event.request.method !== 'GET' || url.origin !== self.location.origin) {
    return
  }
  event.respondWith(
    fetch(event.request)
      .then((res) => {
        if (res && res.status === 200 && res.type === 'basic') {
          const copy = res.clone()
          caches.open(CACHE_NAME).then((c) => c.put(event.request, copy)).catch(() => {})
        }
        return res
      })
      .catch(() => caches.match(event.request))
  )
})
