// The roster, ordered needs you, working, idle.
import type { PendingRequest, Session, Usage } from "../../../../proto/ts/proto.ts";
import { filterOf, pinnedFirst } from "../../sessions/order.ts";
import { mayBeStuck, stateLine } from "../../sessions/row.ts";
import { totalCost } from "../../usage/total.ts";

export interface Group {
  title: "Needs you" | "Working" | "Idle";
  sessions: Session[];
}

// The desk's filters: a session out of Claude usage needs you, as a waiting one does.
const groupOf = (s: Session): Group["title"] => {
  const f = filterOf(s);
  return f === "waiting" ? "Needs you" : f === "working" ? "Working" : "Idle";
};

/** The groups that have sessions. Needs you is oldest first, so the one that
 * has waited longest is on top; the others are newest first, pinned ones
 * before the rest. */
export function roster(sessions: Session[], projectId?: string): Group[] {
  const shown = sessions
    .filter((s) => !projectId || s.projectId === projectId)
    .sort((a, b) => b.stateSince.localeCompare(a.stateSince));
  return (["Needs you", "Working", "Idle"] as const)
    .map((title) => {
      const own = shown.filter((s) => groupOf(s) === title);
      return { title, sessions: title === "Needs you" ? own.reverse() : pinnedFirst(own) };
    })
    .filter((g) => g.sessions.length > 0);
}

const verbs: Record<string, string> = { Edit: "edit", Write: "write", Read: "read", MultiEdit: "edit" };

/** A row's second line. Idle rows say which project, the others what they
 * are doing; one the host is starting again says so, and one that did not
 * start again with the host, or started fresh, says why. */
export function reason(s: Session, project: string, requests: readonly PendingRequest[] = []): string {
  if (s.state === "waiting") {
    if (s.waitingFor === "question") return "asked a question";
    if (s.waitingFor === "plan") return "plan ready";
    if (s.waitingFor === "spawn") return "wants to start a helper";
    if (s.waitingFor === "startup") return "asks something before it starts";
    if (s.waitingFor !== "permission" || !s.tool) return "waiting";
    const asked = requests.find((r) => r.sessionId === s.id && r.outcome === "open" && r.toolName === s.tool);
    const path = (asked?.toolInput as { file_path?: unknown } | undefined)?.file_path;
    const verb = verbs[s.tool];
    return verb && typeof path === "string" ? `wants to ${verb} ${path.split(/[\\/]/).pop()}` : `wants to use ${s.tool}`;
  }
  if (mayBeStuck(s)) return stateLine(s);
  if (s.state === "working") {
    const tool = s.tool ?? "working";
    return s.background > 0 ? `${tool}, ${s.background} in background` : tool;
  }
  if (s.resuming || s.state === "limited") return stateLine(s);
  if (s.notice) return s.notice;
  if (s.state === "idle") return project;
  return stateLine(s);
}

/**
 * A row's second line, after its project's name when several projects are
 * listed together, so two sessions of the same name are told apart. An idle
 * row's line is its project already.
 */
export function cardLine(s: Session, project: string, requests: readonly PendingRequest[], several: boolean): string {
  const why = reason(s, project, requests);
  return several && why !== project ? `${project}: ${why}` : why;
}

/** The last line of the list, or empty when the host has reported nothing. */
export function usageLine(u: Usage | undefined): string {
  const week = u?.windows.find((w) => w.name === "seven_day");
  const five = u?.windows.find((w) => w.name === "five_hour");
  const limit = week ? `Weekly limit ${week.percent}%.` : five ? `5 hour limit ${five.percent}%.` : "";
  const cost = totalCost(u);
  return [limit, cost > 0 ? `Session cost ~$${cost.toFixed(2)}.` : ""].filter(Boolean).join(" ");
}
