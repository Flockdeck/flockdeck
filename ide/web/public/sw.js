// The only service worker, and it only shows notifications (section 8.7 of the
// remote channel specification). It has no fetch handler and no cache, so it
// cannot change or keep a page. It reads nothing a push carries: the text is
// fixed here, and the host sends no content.
self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("push", (event) => {
  event.waitUntil(self.registration.showNotification("Flockdeck", { body: "Something needs you", tag: "flockdeck-waiting", icon: "/icon-waiting-192.png" }));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((open) => (open[0] ? open[0].focus() : self.clients.openWindow("/"))),
  );
});
