// What the limits' views say: the headline, what waiting does, and moving
// sessions back. Loaded with those views, not the first paint.
import type { Limits } from "../../../proto/ts/proto.ts";
import { nameList } from "../app/text.ts";
import { resetText } from "./text.ts";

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
