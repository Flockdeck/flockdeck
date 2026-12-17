// Push to devices: this browser's subscriptions. Each paired machine has the
// service worker (public/sw.js) registered at a scope of its own, with its own
// subscription, so a push says which machine sent it without carrying
// anything, and one machine's notifications can be cleared or turned off
// without touching another's. The relay's key is what the browser subscribes
// with.
import type { PushKinds, PushStatus } from "../../../proto/ts/proto.ts";
import { fromBase64url, toBase64url } from "../net/remote/text.ts";
import { type Storage, readStrings } from "../app/storage.ts";
import type { Permission } from "./notify.ts";

/** The parts of the browser used, so tests can put their own. */
export interface PushBrowser {
  serviceWorker: Pick<ServiceWorkerContainer, "register" | "getRegistration">;
}

/** The machines this browser turned push on for, by id, so one the host dropped is noticed. */
const key = "flockdeck.push";

export const defaultKinds: PushKinds = { waiting: true, finished: false, error: true, helpers: true, limited: true };

export const pushBrowser = (): PushBrowser | undefined =>
  typeof navigator !== "undefined" && "serviceWorker" in navigator && "PushManager" in globalThis ? navigator : undefined;

/**
 * The worker's scope for a machine. public/sw.js reads the id back from it. A
 * machine id is base64url; anything else could climb out of /push/ (a "..")
 * and register the worker over the whole site, so it is refused.
 */
export function pushScope(machine: string): string {
  if (!/^[\w-]+$/.test(machine)) throw new Error("not a machine id");
  return `/push/${machine}/`;
}

const remember = (storage: Storage, machine: string, on: boolean) => {
  const rest = readStrings(storage, key).filter((m) => m !== machine);
  storage.setItem(key, JSON.stringify(on ? [...rest, machine] : rest));
};

/** The machine's own registration; getRegistration also matches a shorter scope. */
async function registrationOf(browser: PushBrowser, scope: string): Promise<ServiceWorkerRegistration | undefined> {
  const r = await browser.serviceWorker.getRegistration(scope);
  return r && new URL(r.scope, "http://x").pathname === scope ? r : undefined;
}

/** Subscribes this browser for the machine and gives back the endpoint to hand its host. */
export async function subscribe(browser: PushBrowser, vapidKey: string, machine: string, storage: Storage): Promise<string> {
  const registration = await browser.serviceWorker.register("/sw.js", { scope: pushScope(machine), updateViaCache: "none" });
  let sub = await registration.pushManager.getSubscription();
  const held = sub?.options.applicationServerKey;
  // The machine is on another relay now, with another key.
  if (sub && held && toBase64url(new Uint8Array(held)) !== vapidKey) {
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64url(vapidKey) });
  remember(storage, machine, true);
  return sub.endpoint;
}

export const blockedText = "Notifications are blocked. Allow them in your browser settings.";

/** What turning push on needs of the window and the machine's host. */
export interface PushOn {
  ask(): Promise<Permission>;
  subscribe(endpoint: string, kinds: PushKinds): Promise<unknown>;
}

/** Asks the browser, subscribes it for the machine and hands the host the endpoint, with the usual kinds. */
export async function pushHere(browser: PushBrowser, host: PushOn, vapidKey: string, machine: string, storage: Storage): Promise<void> {
  if ((await host.ask()) !== "granted") throw new Error(blockedText);
  await host.subscribe(await subscribe(browser, vapidKey, machine, storage), defaultKinds);
}

/** Ends the machine's subscription here, and its worker. A host that pushes to it is told it is gone. */
export async function unsubscribe(browser: PushBrowser, machine: string, storage: Storage): Promise<void> {
  remember(storage, machine, false);
  const registration = await registrationOf(browser, pushScope(machine));
  if (!registration) return;
  await (await registration.pushManager.getSubscription())?.unsubscribe();
  await registration.unregister();
}

/** How long forgetting a machine waits for its host to drop the subscription. */
const hostDropLimit = 5000;

/**
 * Ends push from a machine being forgotten: its host first, while connected,
 * so it stops pushing even if this browser cannot end its own subscription,
 * then this browser's. Neither failing stops the forgetting.
 */
export async function forgetPush(browser: PushBrowser | undefined, machine: string, storage: Storage, host?: { unsubscribe(): Promise<unknown> }): Promise<void> {
  if (host) {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const limit = new Promise((done) => (timer = setTimeout(done, hostDropLimit)));
    await Promise.race([host.unsubscribe().catch(() => {}), limit]);
    clearTimeout(timer);
  }
  if (browser) await unsubscribe(browser, machine, storage).catch(() => {});
}

/** Takes the machine's notifications out of the tray. */
export async function clearNotices(browser: PushBrowser, machine: string): Promise<void> {
  const registration = await registrationOf(browser, pushScope(machine));
  for (const n of (await registration?.getNotifications()) ?? []) n.close();
}

/** What syncPush needs of the connection to the machine. */
export interface PushHost {
  status(): Promise<PushStatus>;
  subscribe(endpoint: string, kinds: PushKinds): Promise<unknown>;
}

/**
 * Checks this browser's push for the machine when it connects. The browser
 * may have ended the subscription and made another, or the host dropped one
 * that stopped working: either way the host is handed the current address.
 * Returns what to tell the person, if anything.
 */
export async function syncPush(browser: PushBrowser, host: PushHost, machine: string, storage: Storage, permission: Permission): Promise<string | undefined> {
  await dropRootWorker(browser);
  const status = await host.status();
  const mine = status.devices.find((d) => d.id === status.self);
  if (!status.self || !status.key || !(mine || readStrings(storage, key).includes(machine))) return;
  if (permission !== "granted") {
    await unsubscribe(browser, machine, storage);
    return "Push to this device stopped because the browser blocks notifications from this page. Allow them, then turn push on again in Settings > Notifications.";
  }
  await host.subscribe(await subscribe(browser, status.key, machine, storage), mine?.kinds ?? defaultKinds);
}

// Before each machine had its own scope, one worker at / served them all.
async function dropRootWorker(browser: PushBrowser): Promise<void> {
  const old = await registrationOf(browser, "/");
  if (!old) return;
  await (await old.pushManager.getSubscription())?.unsubscribe();
  await old.unregister();
}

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

/**
 * Safari on iPhone and iPad gives push only to a page opened from the Home
 * Screen, and keeps what such a page stores apart from Safari's.
 */
export function needsHomeScreen(p: PushPlace): boolean {
  const apple = /iPhone|iPad|iPod/.test(p.platform) || (p.platform === "MacIntel" && p.touchPoints > 1);
  return apple && !p.standalone;
}

/**
 * Why this browser cannot take push, and what to do about it. It is said on
 * a paired device, and a page opened from the Home Screen may not have the
 * keys that Safari has, so it says what to do if it lists no desktop.
 */
export function noPushText(p: PushPlace): string {
  if (needsHomeScreen(p))
    return "On iPhone and iPad, push works from the Home Screen. In Safari, tap Share, then Add to Home Screen, and open Flockdeck from there. If it lists no desktop there, pair this device again from there.";
  return "This browser does not support push notifications.";
}
