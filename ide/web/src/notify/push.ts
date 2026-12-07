// Push to devices: this browser's subscription. The service worker (public/sw.js)
// is registered only when push is switched on, and removed when no machine
// needs it. The relay's key is what the browser subscribes with.
import { fromBase64url, toBase64url } from "../net/remote/text.ts";

/** The parts of the browser used, so tests can put their own. */
export interface PushBrowser {
  serviceWorker: Pick<ServiceWorkerContainer, "register" | "getRegistration">;
}

interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const key = "flockdeck.push";

const machines = (storage: Storage): string[] => {
  try {
    const v: unknown = JSON.parse(storage.getItem(key) ?? "[]");
    return Array.isArray(v) ? v.filter((m) => typeof m === "string") : [];
  } catch {
    return [];
  }
};

export const pushBrowser = (): PushBrowser | undefined =>
  typeof navigator !== "undefined" && "serviceWorker" in navigator && "PushManager" in globalThis ? navigator : undefined;

/** Subscribes this browser and gives back the endpoint to hand the host. */
export async function subscribe(browser: PushBrowser, vapidKey: string, machine: string, storage: Storage): Promise<string> {
  const registration = await browser.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
  let sub = await registration.pushManager.getSubscription();
  const held = sub?.options.applicationServerKey;
  if (sub && held && toBase64url(new Uint8Array(held)) !== vapidKey) {
    if (machines(storage).some((m) => m !== machine)) {
      throw new Error("This browser takes pushes from a machine on another relay. Switch push off there first.");
    }
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(vapidKey) });
  storage.setItem(key, JSON.stringify([...new Set([...machines(storage), machine])]));
  return sub.endpoint;
}

/** Forgets a machine, and with the last one the subscription and the worker. */
export async function unsubscribe(browser: PushBrowser, machine: string, storage: Storage): Promise<void> {
  const left = machines(storage).filter((m) => m !== machine);
  storage.setItem(key, JSON.stringify(left));
  if (left.length > 0) return;
  const registration = await browser.serviceWorker.getRegistration("/");
  if (!registration) return;
  await (await registration.pushManager.getSubscription())?.unsubscribe();
  await registration.unregister();
}
