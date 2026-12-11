// The only service worker, and it only shows notifications (section 8.7 of the
// remote channel specification). It has no fetch handler and no cache, so it
// cannot change or keep a page. It reads nothing a push carries: the text is
// fixed here, and the host sends no content.
//
// Each paired machine registers it at a scope of its own, /push/<machine>/,
// with a subscription of its own, so the scope says which machine pushed
// without the push saying anything. The page uses the same scope to clear that
// machine's notifications and to open that machine on a tap.
self.addEventListener("install", () => self.skipWaiting());

const machine = /^\/push\/([\w-]+)\/$/.exec(new URL(self.registration.scope).pathname)?.[1];

self.addEventListener("push", (event) => {
  event.waitUntil(self.registration.showNotification("Flockdeck", { body: "Something needs you", tag: "flockdeck-waiting", icon: "/icon-waiting-192.png" }));
});

// A tap says only that it was a tap, and for which machine: an open window is
// told so, and a new one is opened with ?from=push&machine=<id>. The phone
// then shows what needs you. The phone and the desk clients have the same
// address, so each open window is asked which it shows, and one showing the
// phone is preferred.
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(async (open) => {
      if (!open[0]) return self.clients.openWindow("/?from=push" + (machine ? "&machine=" + machine : ""));
      const target = (await phoneOf(open)) || open[0];
      target.postMessage("flockdeck-push-tap" + (machine ? ":" + machine : ""));
      return target.focus();
    }),
  );
});

// The browser may end a subscription and make another. The new one is made
// here with the same key, and an open page is told, so it hands the host the
// new address; a page opened later checks it too.
self.addEventListener("pushsubscriptionchange", (event) => {
  event.waitUntil(
    self.registration.pushManager
      .getSubscription()
      .then((now) => now || self.registration.pushManager.subscribe(event.oldSubscription.options))
      .then(() => self.clients.matchAll({ type: "window", includeUncontrolled: true }))
      .then((open) => open.forEach((c) => c.postMessage("flockdeck-push-renewed"))),
  );
});

// phoneOf resolves to the first window that says it shows the phone, or to
// undefined once every window has answered or askFor has passed: a page from
// before this question does not answer.
const askFor = 300;
function phoneOf(open) {
  return new Promise((resolve) => {
    const ports = [];
    let left = open.length;
    const done = (found) => {
      clearTimeout(timer);
      for (const p of ports) p.close();
      resolve(found);
    };
    const timer = setTimeout(() => done(undefined), askFor);
    for (const c of open) {
      const ch = new MessageChannel();
      ports.push(ch.port1);
      // The answer is a window's own, on a port made here; nothing a push
      // carries is read.
      ch.port1.onmessage = ({ data: answer }) => {
        if (answer === "phone") done(c);
        else if (--left === 0) done(undefined);
      };
      try {
        c.postMessage("flockdeck-push-ask", [ch.port2]);
      } catch {
        if (--left === 0) done(undefined);
      }
    }
  });
}
