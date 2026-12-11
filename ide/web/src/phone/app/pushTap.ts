// A tap on a push notification. The push carries nothing, so the phone shows
// what needs you: the one session waiting, or the list.
import type { Session } from "../../../../proto/ts/proto.ts";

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

/** The session a tap opens: the only one waiting, or none for the list. */
export function tapTarget(sessions: readonly Session[]): string | undefined {
  const waiting = sessions.filter((s) => s.state === "waiting");
  return waiting.length === 1 ? waiting[0]!.id : undefined;
}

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
