// A tap on a push notification, passed from the service worker to the page.
// The push carries nothing: tapTarget.ts works out what it opens, on the
// phone or the desk.
import { useEffect } from "preact/hooks";
import { useApp } from "../../app/ctx.ts";
import { useCurrent } from "../../app/store.ts";
import type { TapTarget } from "./tapTarget.ts";

export const tapMessage = "flockdeck-push-tap";
/** The service worker asks each window which client it shows, with a port
 * for the answer: "phone" or "desk". */
export const askMessage = "flockdeck-push-ask";

/** A tap, and the machine whose notification it was when the worker knows it. */
export interface Tap {
  machine?: string;
}

/** The tap that opened this page, if one did. Leaves the address as it is. */
export function pushTapIn(search: string): Tap | undefined {
  const q = new URLSearchParams(search);
  if (q.get("from") !== "push") return undefined;
  return { machine: q.get("machine") ?? undefined };
}

/** Whether this page was opened by a tap, taking the mark out of the address. */
export function takePushTap(loc: { pathname: string; search: string; hash: string }, replace: (url: string) => void): boolean {
  const q = new URLSearchParams(loc.search);
  if (q.get("from") !== "push") return false;
  q.delete("from");
  q.delete("machine");
  const rest = q.toString();
  replace(loc.pathname + (rest ? "?" + rest : "") + loc.hash);
  return true;
}

/** The tap a message from the worker says, if it is one: "flockdeck-push-tap", then ":" and the machine. */
export function tapOf(data: unknown): Tap | undefined {
  if (typeof data !== "string" || !(data === tapMessage || data.startsWith(tapMessage + ":"))) return undefined;
  return { machine: data.slice(tapMessage.length + 1) || undefined };
}

/** Whether a tap is for the machine this window shows. A tap that names none is. */
export const tapIsFor = (tap: Tap, machine: string | undefined) => !tap.machine || !machine || tap.machine === machine;

/** Answers the service worker's question of which client this window shows. */
export function answerAsks(isPhone: () => boolean): () => void {
  const sw = globalThis.navigator?.serviceWorker;
  if (!sw) return () => {};
  const listen = (e: MessageEvent) => {
    if (e.data === askMessage) e.ports[0]?.postMessage(isPhone() ? "phone" : "desk");
  };
  sw.addEventListener("message", listen);
  return () => sw.removeEventListener("message", listen);
}

/** Calls onTap for each tap while the page is open. */
export function onPushTap(onTap: (tap: Tap) => void): () => void {
  const sw = globalThis.navigator?.serviceWorker;
  if (!sw) return () => {};
  const listen = (e: MessageEvent) => {
    const tap = tapOf(e.data);
    if (tap) onTap(tap);
  };
  sw.addEventListener("message", listen);
  return () => sw.removeEventListener("message", listen);
}

/**
 * Acts on a tap in whichever layout the window shows. fromPush: the page was
 * opened by a tap. machineId: the machine shown, as a tap for another is the
 * remote window's to open. go opens what a tap is about, or with undefined,
 * the list of sessions. What that is is worked out only once a tap comes
 * (tapTarget.ts), so that a window's first load does not carry it.
 */
export function usePushTap(fromPush: boolean, machineId: string | undefined, go: (target: TapTarget | undefined) => void): void {
  const app = useApp();
  const opens = useCurrent(go);
  useEffect(() => {
    // A page from before an update cannot load what a tap opens, and shows the list.
    const open = () => void import("./tapTarget.ts").then((m) => m.openWhenRead(app, (t) => opens.current(t)), () => opens.current(undefined));
    if (fromPush) open();
    return onPushTap((tap) => tapIsFor(tap, machineId) && open());
  }, []);
}
