// Tofu PWA Service Worker (ADR 0031): receives encrypted Web Push notifications
// directly from Tofu daemons (no ntfy, no native APK required) and opens the
// exact session on tap.

self.addEventListener('install', () => {
  self.skipWaiting()
})

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim())
})

self.addEventListener('push', (event) => {
  if (!event.data) return
  let note = null
  try {
    note = event.data.json()
  } catch {
    note = { title: 'Tofu', body: event.data.text() }
  }
  if (!note) return
  const tag = note.seq || 'tofu'
  if (note.clear) {
    event.waitUntil(
      self.registration.getNotifications({ tag }).then((list) => {
        for (const n of list) n.close()
      }),
    )
    return
  }
  const title = note.title || 'Tofu'
  const options = {
    body: note.body || '',
    icon: '/apple-touch-icon.png',
    badge: '/favicon.png',
    tag,
    renotify: !!note.urgent,
    requireInteraction: !!note.urgent,
    data: {
      device: note.device || '',
      session: note.session || '',
    },
  }
  event.waitUntil(self.registration.showNotification(title, options))
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const { device, session } = event.notification.data || {}
  const hash =
    device && session ? `#/s/${encodeURIComponent(device)}/${encodeURIComponent(session)}` : '#/'
  const targetUrl = new URL(hash, self.location.origin).href

  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((clients) => {
      for (const c of clients) {
        if ('focus' in c) {
          // Route via postMessage instead of c.navigate() so the SPA keeps live
          // terminals and the in-memory PIN vault key instead of reloading.
          c.postMessage({ type: 'tofu.open', device: device || '', session: session || '' })
          return c.focus()
        }
      }
      if (self.clients.openWindow) return self.clients.openWindow(targetUrl)
    }),
  )
})
