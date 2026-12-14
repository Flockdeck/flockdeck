// A tap on a push notification. The push carries nothing, so the phone shows
// what needs you: the one session waiting, a helper that has just finished,
// or the list.
import type { Device, Session } from "../../../../proto/ts/proto.ts";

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

/** What a tap opens: a session, a helper's branch, the team, or the devices. */
export type TapTarget = { kind: "session" | "branch"; sessionId: string } | { kind: "team" } | { kind: "devices" };

/** How recently a helper finished for a tap to be about it. */
const justFinished = 15 * 60_000;

/**
 * What a tap opens: the devices, when one was added by email in the last few
 * minutes and is not confirmed, so that it can be removed; else the only
 * session waiting; with none waiting, the helper that finished in the last
 * few minutes, on its branch, or the team when several did; else nothing,
 * for the list.
 */
export function tapTarget(sessions: readonly Session[], now = Date.now(), devices: readonly Device[] = []): TapTarget | undefined {
  if (devices.some((d) => d.needsCode && now - Date.parse(d.addedAt) < justFinished)) return { kind: "devices" };
  const waiting = sessions.filter((s) => s.state === "waiting");
  if (waiting.length === 1) return { kind: "session", sessionId: waiting[0]!.id };
  if (waiting.length > 1) return undefined;
  const done = sessions.filter((s) => s.parentId && s.state === "finished" && now - Date.parse(s.stateSince) < justFinished);
  if (done.length === 1) return { kind: "branch", sessionId: done[0]!.id };
  return done.length > 1 ? { kind: "team" } : undefined;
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
