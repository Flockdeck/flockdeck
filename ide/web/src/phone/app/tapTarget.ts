// What a tap on a push notification opens, worked out by the phone once it has
// the sessions and devices. Kept apart from pushTap.ts, which every page loads
// first, as only the phone reads it.
import type { Device, Session } from "../../../../proto/ts/proto.ts";

/** What a tap opens: a session, a helper's branch, the team, or the devices. */
export type TapTarget = { kind: "session" | "branch"; sessionId: string } | { kind: "team" } | { kind: "devices" };

/** How recently a helper finished for a tap to be about it. */
const justFinished = 15 * 60_000;

/**
 * What a tap opens: the devices, when one was added by email in the last few
 * minutes and is not confirmed, so that it can be removed; else the only
 * session that needs you, waiting or out of Claude usage, where it asks;
 * with none, the helper that finished in the last
 * few minutes, on its branch, or the team when several did; else nothing,
 * for the list.
 */
export function tapTarget(sessions: readonly Session[], now = Date.now(), devices: readonly Device[] = []): TapTarget | undefined {
  if (devices.some((d) => d.needsCode && now - Date.parse(d.addedAt) < justFinished)) return { kind: "devices" };
  // A session out of usage asks whether to go on locally or wait, so it needs you as one waiting does.
  const waiting = sessions.filter((s) => s.state === "waiting" || s.state === "limited");
  if (waiting.length === 1) return { kind: "session", sessionId: waiting[0]!.id };
  if (waiting.length > 1) return undefined;
  const done = sessions.filter((s) => s.parentId && s.state === "finished" && now - Date.parse(s.stateSince) < justFinished);
  if (done.length === 1) return { kind: "branch", sessionId: done[0]!.id };
  return done.length > 1 ? { kind: "team" } : undefined;
}
