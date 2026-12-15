// Sessions that wait or finish together, as a team's helpers do, are told
// in one notice that names them, not one notice each that replaces the last.
import { nameList } from "../app/text.ts";

/** How close together notices of one kind join into one, in ms. */
export const burstMs = 8000;

export interface Burst {
  kind: "waiting" | "finished" | "limited" | "stuck";
  /** The sessions, oldest first. */
  ids: string[];
  names: string[];
  /** When the last joined. */
  at: number;
}

/** The burst with session s in it: the last one, if it is of this kind and recent, or a new one. */
export function joinBurst(last: Burst | undefined, kind: Burst["kind"], s: { id: string; name: string }, now: number): Burst {
  if (!last || last.kind !== kind || now - last.at >= burstMs) return { kind, ids: [s.id], names: [s.name], at: now };
  const at = last.ids.indexOf(s.id);
  // A session told again moves to the end.
  const ids = [...last.ids.filter((_, i) => i !== at), s.id];
  const names = [...last.names.filter((_, i) => i !== at), s.name];
  return { kind, ids, names, at: now };
}

/** What a notice of several says: "3 sessions are waiting: a, b and c". */
export const burstText = (b: Burst): string =>
  `${b.ids.length} sessions ${b.kind === "waiting" ? "are waiting" : b.kind === "limited" ? "are out of Claude usage" : b.kind === "stuck" ? "may be stuck" : "have finished"}: ${nameList(b.names)}`;

/** Whether a system notification may show now: not again within a burst of the last. */
export const mayAlert = (lastAlert: number | undefined, now: number): boolean => lastAlert === undefined || now - lastAlert >= burstMs;
