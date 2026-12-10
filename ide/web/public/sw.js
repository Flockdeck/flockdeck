// The only service worker, and it only shows notifications (section 8.7 of the
// remote channel specification). It has no fetch handler and no cache, so it
// cannot change or keep a page. It reads nothing a push carries: the text is
// fixed here, and the host sends no content.
self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("push", (event) => {
  event.waitUntil(self.registration.showNotification("Flockdeck", { body: "Something needs you", tag: "flockdeck-waiting", icon: "/icon-waiting-192.png" }));
});

// A tap says only that it was a tap: an open window is told so, and a new one
// is opened with ?from=push. The phone then shows what needs you.
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((open) => {
      if (!open[0]) return self.clients.openWindow("/?from=push");
      open[0].postMessage("flockdeck-push-tap");
      return open[0].focus();
    }),
  );
});
