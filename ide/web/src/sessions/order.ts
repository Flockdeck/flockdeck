// What the entry needs to know of sessions: which wait, their order in the
// list, and whether one may have moved git. The rest of what a list says is
// in model.ts, loaded with the views.
import type { Session } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";

export const checkoutName = (s: Pick<Session, "checkout">) => visible(s.checkout.replace(/[\\/]+$/, "").split(/[\\/]/).pop() ?? "");

/** The list with its pinned sessions first, each part in the order it was in. */
export const pinnedFirst = <T extends Pick<Session, "pinned">>(list: readonly T[]): T[] => [
  ...list.filter((s) => s.pinned),
  ...list.filter((s) => !s.pinned),
];

/** Waits for you: at a prompt, or limited and asking where to go on. As its dot and the Waiting group say. */
const waits = (s: Pick<Session, "state">) => s.state === "waiting" || s.state === "limited";

/** Waiting sessions, the one that has waited longest first, as the phone's
 * Needs you lists them. */
export const waiting = (sessions: Session[]) => sessions.filter(waits).sort((a, b) => a.stateSince.localeCompare(b.stateSince));

/**
 * How many sessions wait for you: the one count the Sessions button, Next
 * waiting, the page's title and the app's badge all show. A session of a
 * closed project counts, since opening it offers to reopen its folder.
 */
export const waitingCount = (sessions: readonly Pick<Session, "state">[] | undefined): number =>
  sessions?.filter(waits).length ?? 0;

/** What a notice says of a waiting session. */
export const waitingText = (s: Session) => {
  const line = needsLine(s);
  return line === "Waiting" ? `${s.name} is waiting` : `${s.name} ${line[0]!.toLowerCase()}${line.slice(1)}`;
};

/** The waiting session one step on from the current one, going round. */
export const nextWaiting = (sessions: Session[], current: string | undefined, step: 1 | -1): Session | undefined =>
  stepThrough(waiting(sessions), current, step);

/** The session step places from current in list, round from the end; from none, the first or the last. */
function stepThrough(list: Session[], current: string | undefined, step: 1 | -1): Session | undefined {
  if (list.length === 0) return undefined;
  const at = list.findIndex((s) => s.id === current);
  if (at < 0) return list[step === 1 ? 0 : list.length - 1];
  return list[(at + step + list.length) % list.length];
}

/** The open projects that have sessions, in the projects' order, each with its sessions pinned first: the Sessions list. */
export function sessionGroups<P extends { id: string }>(sessions: readonly Session[], projects: readonly P[]): { p: P; list: Session[] }[] {
  return projects.map((p) => ({ p, list: pinnedFirst(sessions.filter((s) => s.projectId === p.id)) })).filter((g) => g.list.length > 0);
}

/** How the Sessions list groups its sessions: by project, or by state. */
export type Grouping = "project" | "state";

/** Whether the host has marked the session as maybe stuck: working, yet quiet and idle for minutes. */
export const mayBeStuck = (s: Pick<Session, "state"> & Partial<Pick<Session, "stuckSince">>): boolean => s.state === "working" && !!s.stuckSince;

/** The state groups, in the order the list shows them: what needs you first, then what may be stuck. */
export const stateGroupNames = { waiting: "Waiting", stuck: "May be stuck", working: "Working", idle: "Idle", finished: "Finished" } as const;

export type StateGroup = keyof typeof stateGroupNames;

/** The state group a session is in: an idle or unknown one is Idle. */
export const stateGroupOf = (s: Pick<Session, "state"> & Partial<Pick<Session, "resuming" | "stuckSince">>): StateGroup => (mayBeStuck(s) ? "stuck" : (filterOf(s) ?? "idle"));

/**
 * The sessions of the open projects by state, the groups that have any.
 * Waiting sessions are the one that has waited longest first, pinned or not,
 * as Needs you and Next waiting go through them; the other groups have their
 * pinned sessions first.
 */
export function stateGroups(sessions: readonly Session[], projects: readonly { id: string }[]): { state: StateGroup; list: Session[] }[] {
  const open = sessions.filter((s) => projects.some((p) => p.id === s.projectId));
  return (Object.keys(stateGroupNames) as StateGroup[])
    .map((state) => {
      const list = open.filter((s) => stateGroupOf(s) === state);
      return { state, list: state === "waiting" ? waiting(list) : pinnedFirst(list) };
    })
    .filter((g) => g.list.length > 0);
}

/** The sessions of the open projects in the Sessions list's order, as grouped. */
export const listOrder = (sessions: readonly Session[], projects: readonly { id: string }[], grouping: Grouping): Session[] =>
  (grouping === "state" ? stateGroups(sessions, projects) : sessionGroups(sessions, projects)).flatMap((g) => withHelpers(g.list).map((r) => r.s));

/** The next or previous session of the open projects, as the Sessions list orders them. */
export const nextSession = (sessions: readonly Session[], projects: readonly { id: string }[], current: string | undefined, step: 1 | -1, grouping: Grouping = "project") =>
  stepThrough(listOrder(sessions, projects, grouping), current, step);

export function needsLine(s: Session): string {
  if (s.waitingFor === "question") return "Asked a question";
  if (s.waitingFor === "plan") return "Wants a plan approved";
  if (s.waitingFor === "spawn") return "Wants to start a helper";
  if (s.waitingFor === "startup") return "Asks something in its pane before it starts";
  if (s.waitingFor === "permission" && s.tool) return `Wants to use ${s.tool}`;
  return "Waiting";
}

/** The size a terminal starts at, before the window that shows it sizes it. */
export const termSize = { cols: 80, rows: 24 };

/**
 * Whether a session's event can mean git changed in the checkout the window
 * shows (at, a path), so its status is worth reading again: the session works
 * there, and its work moved on. A session in another worktree, or an event
 * that changes only a name or a setting, cannot, and git status is not cheap
 * in a large repository.
 */
export function mayMoveGit(old: Session | undefined, now: Session, projectId: string | undefined, at: string | undefined): boolean {
  if (now.projectId !== projectId || now.checkout !== at) return false;
  if (!old || old.checkout !== now.checkout) return true;
  const files = old.filesTouched ?? [];
  const nowFiles = now.filesTouched ?? [];
  return (
    old.state !== now.state || old.tool !== now.tool || old.background !== now.background ||
    files.length !== nowFiles.length || files.some((f, i) => f !== nowFiles[i])
  );
}

/** The states the Sessions list can show alone. */
export type StateFilter = "all" | "waiting" | "working" | "finished";

/**
 * Which of the list's state filters a session is under: an idle or unknown
 * one is under All only. One starting again is working, as its dot and the
 * phone's list say, though its last process has exited.
 */
export function filterOf(s: Pick<Session, "state"> & Partial<Pick<Session, "resuming">>): Exclude<StateFilter, "all"> | undefined {
  if (waits(s)) return "waiting";
  if (s.state === "working" || s.state === "starting" || s.resuming) return "working";
  if (s.state === "finished" || s.state === "exited") return "finished";
  return undefined;
}

/**
 * The list with each helper after the session that started it, a step in,
 * and its own helpers after it. A helper whose parent is not in the list
 * stays where it was, at the first step.
 */
export function withHelpers<T extends Pick<Session, "id" | "parentId">>(list: readonly T[]): { s: T; depth: number }[] {
  const ids = new Set(list.map((s) => s.id));
  // Each session's helpers, in list order: read once, not by a pass over the list for each session.
  const helpers = new Map<string, T[]>();
  for (const s of list) {
    if (!s.parentId) continue;
    const of = helpers.get(s.parentId);
    if (of) of.push(s);
    else helpers.set(s.parentId, [s]);
  }
  const out: { s: T; depth: number }[] = [];
  const seen = new Set<string>();
  const walk = (s: T, depth: number) => {
    if (seen.has(s.id)) return;
    seen.add(s.id);
    out.push({ s, depth });
    for (const c of helpers.get(s.id) ?? []) walk(c, depth + 1);
  };
  for (const s of list) if (!s.parentId || !ids.has(s.parentId)) walk(s, 0);
  // Sessions that name each other as parent, which the host never sends, are still listed.
  for (const s of list) walk(s, 0);
  return out;
}
