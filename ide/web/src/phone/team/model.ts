// What the phone says of the team where the sessions are listed.
import type { Helper } from "../../../../proto/ts/proto.ts";
import { plural } from "../../app/text.ts";

/** The Team entry above the sessions: how many helpers, and how many finished. */
export function teamText(helpers: readonly Pick<Helper, "finished">[]): string {
  const done = helpers.filter((h) => h.finished).length;
  return `Team: ${plural(helpers.length, "helper")}${done ? `, ${done} finished` : ""}`;
}

/** How many levels a row is indented at most: a 375 px screen keeps room for the names. */
export const maxIndent = 2;

/** A row's left padding, in px, for its depth in the team. */
export const indentOf = (depth: number) => 12 + 16 * Math.min(depth, maxIndent);

/** Past the indent, a row says who started it, as the indent no longer can. */
export const startedBy = (depth: number, parent: string | undefined) => (depth > maxIndent && parent ? `started by ${parent}` : undefined);
