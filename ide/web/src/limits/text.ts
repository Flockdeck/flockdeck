// What the window says when Claude's usage has run out. Apart from the
// rest of the limits code, as the first paint needs only these lines.
import type { Limits, Session } from "../../../proto/ts/proto.ts";
import { clock, day } from "../app/time.ts";
import { nameList } from "../app/text.ts";

/** A reset time in Unix seconds as people read it: 18:00 today, else with its day. */
export function resetText(at: number, now = new Date()): string {
  const when = new Date(at * 1000);
  return when.toDateString() === now.toDateString() ? clock(when) : `${day(when)} ${clock(when)}`;
}

/**
 * What Wait says happens next. Credit comes back when it is added, not at a
 * reset, so a billing limit says to add it.
 */
export function waitText(l: Pick<Limits, "reason" | "resetsAt"> | undefined): string {
  if (l?.reason === "billing") return "Waiting for Claude's credit. Once you've added credit, send the session a message to carry on.";
  return `Waiting for Claude's usage to reset${l?.resetsAt ? ` at ${resetText(l.resetsAt)}` : ""}. Send the session a message then to carry on.`;
}

/** The headline of a limit: what ran out and, when known, until when. */
export function limitTitle(l: Pick<Limits, "reason" | "resetsAt">, now = new Date()): string {
  const what = l.reason === "billing" ? "Claude's credit has run out" : "Claude's usage limit is reached";
  return l.resetsAt ? `${what} until ${resetText(l.resetsAt, now)}` : what;
}

/**
 * What a notice says of a session that ran out. elsewhere names the provider
 * its notice offers to continue on; with none, it cannot continue elsewhere
 * until one is added.
 */
export const limitedText = (s: Pick<Session, "name" | "limit">, elsewhere: string | undefined) =>
  `${s.name} is out of Claude usage${s.limit?.resetsAt ? ` until ${resetText(s.limit.resetsAt)}` : ""}: ${elsewhere ? `continue it on ${elsewhere} or wait` : "add another provider to continue it meanwhile, or wait"}`;

/** What a session waiting for its turn to end before it moves says. */
export const movingText = "It moves once its turn ends, so the turn is not cut short.";

/** What moving a session now, in the middle of its turn, asks first. */
export const moveNowText = (to: string) =>
  `Its turn stops part way, and it starts again on ${to}, resuming its conversation. Tell it to carry on once it has.`;

/**
 * What Move back says of the moved sessions in a turn: the host moves them once
 * the turn ends, or with afterTurn false, an older host's are offered then.
 */
export function busyText(names: readonly string[], afterTurn: boolean): string {
  const one = names.length === 1;
  const who = nameList(names);
  return afterTurn
    ? `${who} ${one ? "is" : "are"} in the middle of a turn, so ${one ? "it moves" : "they move"} once ${one ? "it ends" : "each ends"}.`
    : `${who} ${one ? "is" : "are"} offered once ${one ? "its" : "their"} turn ends.`;
}
