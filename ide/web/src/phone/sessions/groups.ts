// p-list: the roster, ordered needs you, working, idle.
import type { Session } from "../../../../proto/ts/proto.ts";
import { needsLine, stateLine } from "../../sessions/model.ts";

export interface Group {
  title: "Needs you" | "Working" | "Idle";
  sessions: Session[];
}

const groupOf = (s: Session): Group["title"] =>
  s.state === "waiting" ? "Needs you" : s.state === "working" || s.state === "starting" ? "Working" : "Idle";

/** The groups that have sessions, each newest first. */
export function roster(sessions: Session[], projectId?: string): Group[] {
  const shown = sessions
    .filter((s) => !projectId || s.projectId === projectId)
    .sort((a, b) => b.stateSince.localeCompare(a.stateSince));
  return (["Needs you", "Working", "Idle"] as const)
    .map((title) => ({ title, sessions: shown.filter((s) => groupOf(s) === title) }))
    .filter((g) => g.sessions.length > 0);
}

export const reason = (s: Session): string => (s.state === "waiting" ? needsLine(s) : stateLine(s));
