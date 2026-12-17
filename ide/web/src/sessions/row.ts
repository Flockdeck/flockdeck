// What a session's row in a list says: its dot, its state line and how long
// it has waited, and whether a search finds it. The phone's first load needs
// these and little else of model.ts.
import type { Session, WaitKind } from "../../../proto/ts/proto.ts";
import { plural } from "../app/text.ts";
import { clock } from "../app/time.ts";
import { resetText } from "../limits/text.ts";
import { checkoutName } from "./order.ts";

export type Dot = "waiting" | "working" | "idle" | "finished" | "failed" | "unknown";

export function dot(s: Session): Dot {
  if (s.resuming) return "working";
  // It needs the person to look, as one that waits does.
  if (mayBeStuck(s)) return "waiting";
  if (s.state === "exited") return "failed";
  if (s.state === "starting") return "working";
  // It waits for the person to choose: continue locally or wait.
  if (s.state === "limited") return "waiting";
  return s.state;
}

const time = (iso: string) => clock(new Date(iso));

const kinds: Record<WaitKind, string> = { permission: "permission", question: "question", plan: "plan", spawn: "start a helper", startup: "a startup prompt in its pane" };

export { mayBeStuck } from "./order.ts";
import { mayBeStuck } from "./order.ts";

/** What a session is doing, as its row says it, and whether a move waits for its turn. */
export function stateLine(s: Session): string {
  const line = doing(s);
  return s.movingTo ? `${line}, moves once the turn ends` : line;
}

function doing(s: Session): string {
  if (s.resuming) return "starting again";
  if (mayBeStuck(s)) return "may be stuck";
  switch (s.state) {
    case "waiting": {
      const what = s.waitingFor === "permission" && s.tool ? s.tool : s.waitingFor ? kinds[s.waitingFor] : "";
      return what ? `waiting: ${what}` : "waiting";
    }
    case "working": {
      const tool = s.tool ? `: ${s.tool}` : "";
      return `working${tool}${s.background > 0 ? `, ${s.background} in background` : ""}`;
    }
    case "unknown":
      return `unknown since ${time(s.stateSince)}`;
    case "exited":
      return "exited";
    case "limited":
      return s.limit?.resetsAt ? `out of Claude usage until ${resetText(s.limit.resetsAt)}` : "out of Claude usage";
    default:
      return s.state;
  }
}

/** The heading of what a session did on its branch. */
export const branchTitle = (s: Pick<Session, "name">) => `${s.name} on its branch`;

/**
 * The files the session edited, newest first, relative to its folder, and how
 * many it edited outside the folder, which the host keeps as absolute paths.
 */
/**
 * An edited file's path in the folder on screen, shown: the session's own
 * folder, or a project folder that holds it, where the path gains the
 * folders between them.
 */
export function editedPath(shown: string, folder: string, path: string): string {
  const slashed = (p: string) => p.replace(/\\/g, "/").replace(/\/+$/, "");
  const root = slashed(shown);
  const at = slashed(folder);
  return (at !== root && at.startsWith(root + "/") ? at.slice(root.length + 1) + "/" : "") + path;
}

/** How often waited times move, on the desk's rows, Needs you and the phone's list alike. */
export const waitedEvery = 10_000;

export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86_400) return `${Math.round(s / 3600)} h`;
  return `${Math.round(s / 86_400)} d`;
}

/** With this many sessions or more, a list of them offers a way to find one: on the desk, the state filter and search. */
export const filterFrom = 5;

/** How many sessions a filter leaves, as read out. */
export const shownText = (n: number): string => (n === 0 ? "No sessions match." : `${plural(n, "session")} shown.`);

/** Whether every word of query is in the session's name, folder, state line or project's name, case aside. */
export function sessionMatches(s: Session, query: string, project = ""): boolean {
  const text = `${s.name} ${checkoutName(s)} ${stateLine(s)} ${project}`.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => text.includes(w));
}
