// What the window says when Claude's usage has run out, and where a session
// can continue meanwhile.
import type { Limits, Provider, Session } from "../../../proto/ts/proto.ts";
import { clock, day } from "../app/time.ts";
import { anthropicId, isAnthropic } from "../providers/model.ts";

/** A reset time in Unix seconds as people read it: 18:00 today, else with its day. */
export function resetText(at: number, now = new Date()): string {
  const when = new Date(at * 1000);
  return when.toDateString() === now.toDateString() ? clock(when) : `${day(when)} ${clock(when)}`;
}

/** The headline of a limit: what ran out and, when known, until when. */
export function limitTitle(l: Pick<Limits, "reason" | "resetsAt">, now = new Date()): string {
  const what = l.reason === "billing" ? "Claude's credit has run out" : "Claude's usage limit is reached";
  return l.resetsAt ? `${what} until ${resetText(l.resetsAt, now)}` : what;
}

/**
 * The providers a session can continue on, and the one offered first: its
 * project's when that is another provider, else the first local one, else
 * the first.
 */
export function continueChoices(providers: readonly Provider[], projectProvider: string | undefined): { list: Provider[]; first: string | undefined } {
  const list = providers.filter((p) => !isAnthropic(p.id));
  const first = list.find((p) => p.id === projectProvider) ?? list.find((p) => p.kind === "ollama") ?? list[0];
  return { list, first: first?.id };
}

/** What a notice says of a session that ran out. */
export const limitedText = (s: Pick<Session, "name" | "limit">) =>
  `${s.name} is out of Claude usage${s.limit?.resetsAt ? ` until ${resetText(s.limit.resetsAt)}` : ""}: continue it locally or wait`;

/** The sessions that left Anthropic when it ran out, to offer the way back once it has reset. */
export const movedOff = (sessions: readonly Session[]) => sessions.filter((s) => s.movedFrom === anthropicId && s.state !== "exited");
