// Push to devices: this browser's subscription. The service worker (public/sw.js)
// is registered only when push is switched on, and removed when no machine
// needs it. The relay's key is what the browser subscribes with.
import { fromBase64url, toBase64url } from "../net/remote/text.ts";
import { type Storage, readStrings } from "../app/storage.ts";

/** The parts of the browser used, so tests can put their own. */
export interface PushBrowser {
  serviceWorker: Pick<ServiceWorkerContainer, "register" | "getRegistration">;
}

const key = "flockdeck.push";

export const pushBrowser = (): PushBrowser | undefined =>
  typeof navigator !== "undefined" && "serviceWorker" in navigator && "PushManager" in globalThis ? navigator : undefined;

/** Where this page runs, as far as push cares. */
export interface PushPlace {
  /** navigator.platform, and maxTouchPoints, as an iPad says it is a Mac. */
  platform: string;
  touchPoints: number;
  /** Opened from the Home Screen. */
  standalone: boolean;
}

export const pushPlace = (): PushPlace => ({
  platform: globalThis.navigator?.platform ?? "",
  touchPoints: globalThis.navigator?.maxTouchPoints ?? 0,
  standalone: globalThis.matchMedia?.("(display-mode: standalone)").matches ?? false,
});

/** Why this browser cannot take push, and what to do about it. */
export function noPushText(p: PushPlace): string {
  const apple = /iPhone|iPad|iPod/.test(p.platform) || (p.platform === "MacIntel" && p.touchPoints > 1);
  // Safari on iPhone and iPad gives push only to a page opened from the Home Screen.
  if (apple && !p.standalone) return "On iPhone and iPad, push works from the Home Screen. In Safari, tap Share, then Add to Home Screen, and open Flockdeck from there.";
  return "This browser does not support push notifications.";
}

/** Subscribes this browser and gives back the endpoint to hand the host. */
export async function subscribe(browser: PushBrowser, vapidKey: string, machine: string, storage: Storage): Promise<string> {
  const registration = await browser.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
  let sub = await registration.pushManager.getSubscription();
  const held = sub?.options.applicationServerKey;
  if (sub && held && toBase64url(new Uint8Array(held)) !== vapidKey) {
    if (readStrings(storage, key).some((m) => m !== machine)) {
      throw new Error("This browser already gets push notifications through another relay. Turn push off for that machine first.");
    }
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(vapidKey) });
  storage.setItem(key, JSON.stringify([...new Set([...readStrings(storage, key), machine])]));
  return sub.endpoint;
}

/** Forgets a machine, and with the last one the subscription and the worker. */
export async function unsubscribe(browser: PushBrowser, machine: string, storage: Storage): Promise<void> {
  const left = readStrings(storage, key).filter((m) => m !== machine);
  storage.setItem(key, JSON.stringify(left));
  if (left.length > 0) return;
  const registration = await browser.serviceWorker.getRegistration("/");
  if (!registration) return;
  await (await registration.pushManager.getSubscription())?.unsubscribe();
  await registration.unregister();
}
