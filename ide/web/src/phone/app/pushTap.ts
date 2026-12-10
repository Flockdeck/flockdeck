// A tap on a push notification. The push carries nothing, so the phone shows
// what needs you: the one session waiting, or the list.
import type { Session } from "../../../../proto/ts/proto.ts";

export const tapMessage = "flockdeck-push-tap";

/** Whether this page was opened by a tap, taking the mark out of the address. */
export function takePushTap(loc: { pathname: string; search: string; hash: string }, replace: (url: string) => void): boolean {
  const q = new URLSearchParams(loc.search);
  if (q.get("from") !== "push") return false;
  q.delete("from");
  const rest = q.toString();
  replace(loc.pathname + (rest ? "?" + rest : "") + loc.hash);
  return true;
}

/** The session a tap opens: the only one waiting, or none for the list. */
export function tapTarget(sessions: readonly Session[]): string | undefined {
  const waiting = sessions.filter((s) => s.state === "waiting");
  return waiting.length === 1 ? waiting[0]!.id : undefined;
}

/** Calls onTap for each tap while the page is open. */
export function onPushTap(onTap: () => void): () => void {
  const sw = globalThis.navigator?.serviceWorker;
  if (!sw) return () => {};
  const listen = (e: MessageEvent) => e.data === tapMessage && onTap();
  sw.addEventListener("message", listen);
  return () => sw.removeEventListener("message", listen);
}
