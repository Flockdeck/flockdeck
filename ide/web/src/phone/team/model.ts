// What the phone says of the team where the sessions are listed.
import type { Helper } from "../../../../proto/ts/proto.ts";
import { plural } from "../../app/text.ts";

/** The Team entry above the sessions: how many helpers, and how many finished. */
export function teamText(helpers: readonly Pick<Helper, "finished">[]): string {
  const done = helpers.filter((h) => h.finished).length;
  return `Team: ${plural(helpers.length, "helper")}${done ? `, ${done} finished` : ""}`;
}
