// Where a session that ran out of Claude usage can continue meanwhile, and
// which sessions left Anthropic for that.
import type { Provider, Session } from "../../../proto/ts/proto.ts";
import { anthropicId, isAnthropic, runsHere } from "../providers/model.ts";

/**
 * The providers a session can continue on, and the one offered first: its
 * project's when that is another provider, else the first local one, else
 * the first.
 */
export function continueChoices(providers: readonly Provider[], projectProvider: string | undefined): { list: Provider[]; first: string | undefined } {
  const list = providers.filter((p) => !isAnthropic(p.id));
  const first = list.find((p) => p.id === projectProvider) ?? list.find((p) => runsHere(p.kind)) ?? list[0];
  return { list, first: first?.id };
}

/** The sessions that left Anthropic when it ran out, to offer the way back once Claude can be used again. */
export const movedOff = (sessions: readonly Session[]) => sessions.filter((s) => s.movedFrom === anthropicId && s.state !== "exited");

/** Whether a move cuts nothing short: a move starts the session again, so one at work or asking would lose its turn. */
export const betweenTurns = (s: Session) => s.state !== "working" && s.state !== "waiting";
