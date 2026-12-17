// What the window says when Claude's usage has run out: a session's notice
// and the reset time. Apart from the rest of the limits' words (words.ts), as
// the first paint needs only these lines.
import type { Session } from "../../../proto/ts/proto.ts";
import { clock, day } from "../app/time.ts";

/** A reset time in Unix seconds as people read it: 18:00 today, else with its day. */
export function resetText(at: number, now = new Date()): string {
  const when = new Date(at * 1000);
  return when.toDateString() === now.toDateString() ? clock(when) : `${day(when)} ${clock(when)}`;
}

/**
 * What a notice says of a session that ran out. elsewhere names the provider
 * its notice offers to continue on; with none, it cannot continue elsewhere
 * until one is added.
 */
export const limitedText = (s: Pick<Session, "name" | "limit">, elsewhere: string | undefined) =>
  `${s.name} is out of Claude usage${s.limit?.resetsAt ? ` until ${resetText(s.limit.resetsAt)}` : ""}: ${elsewhere ? `continue it on ${elsewhere} or wait` : "add another provider to continue it meanwhile, or wait"}`;
