// What a commit box says while a session is writing in the same checkout:
// a file it is part way through would be committed as it is.
import type { Session } from "../../../proto/ts/proto.ts";
import { useAppPick } from "../app/ctx.ts";
import { sameCheckout } from "../repos/repos.ts";

/** The sessions working in checkout, which "" is the project's own folder for. */
export const writers = (sessions: readonly Session[], projectId: string | undefined, checkout: string, root: string): Session[] =>
  sessions.filter((s) => s.projectId === projectId && (s.state === "working" || s.state === "starting") && sameCheckout(s.checkout, checkout, root));

export function writersText(working: readonly Session[]): string | undefined {
  if (working.length === 0) return undefined;
  const who = working.length === 1 ? `${working[0]!.name} is` : `${working.length} sessions are`;
  return `${who} working in this checkout. A file being written now would be committed half done: check the diff, or commit once ${working.length === 1 ? "it stops" : "they stop"}.`;
}

/** The line under a commit box, said as it appears and as it goes. */
export function Writers() {
  const { sessions = [], projectId, checkout, projects } = useAppPick("sessions", "projectId", "checkout", "projects");
  const root = projects?.find((p) => p.id === projectId)?.root ?? "";
  const text = writersText(writers(sessions, projectId, checkout, root));
  return (
    <span class={text ? "is-waiting" : "sr"} aria-live="polite">
      {text}
    </span>
  );
}
