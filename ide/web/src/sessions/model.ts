// What a session list says about sessions.
import type { Session, SessionStats, WaitKind } from "../../../proto/ts/proto.ts";
import { plural, visible } from "../app/text.ts";
import { clock } from "../app/time.ts";
import { isScratch } from "../scratch/model.ts";
import { resetText } from "../limits/text.ts";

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

/** What a session about to be started again by the host says in place of its terminal. */
export const resumingText = "Flockdeck is starting this session again. It resumes its conversation.";

/** Whether the host has marked the session as maybe stuck: working, yet quiet and idle for minutes. */
export const mayBeStuck = (s: Pick<Session, "state" | "stuckSince">): boolean => s.state === "working" && !!s.stuckSince;

/** What a session marked as maybe stuck says beside End and Restart. */
export const stuckText = "Claude has written nothing, sent no events and used no CPU for several minutes. Restart resumes its conversation.";

/** The state in words. The dot is never the only way it is told. */
/**
 * What a screen reader hears of a session's state as it changes: the state
 * line, without the tool a working session is running, which changes with
 * every step and would be read out each time.
 */
export const heardState = (s: Session): string => (s.state === "working" && !s.resuming && !mayBeStuck(s) ? "working" : stateLine(s));

export function stateLine(s: Session): string {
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


export function processLine(s: SessionStats): string {
  const cpu = s.cpuPercent === undefined ? "" : `CPU ${Math.round(s.cpuPercent)}%, `;
  return `${cpu}memory ${Math.round(s.memory / (1 << 20))} MB, ${plural(s.processes, "process", "processes")}`;
}

/** The heading of what a session did on its branch. */
export const branchTitle = (s: Pick<Session, "name">) => `${s.name} on its branch`;

export const checkoutName = (s: Pick<Session, "checkout">) => visible(s.checkout.replace(/[\\/]+$/, "").split(/[\\/]/).pop() ?? "");

/** A file's breadcrumb. One from a worktree names it, so it does not read as the project folder's copy. */
export function crumbPath(project: { name: string; root: string } | undefined, checkout: string, path: string): string {
  const worktree = isScratch(checkout) ? "Scratches" : checkout && checkout !== project?.root ? checkoutName({ checkout }) : undefined;
  return [project?.name, worktree, ...path.split("/").map(visible)].filter(Boolean).join(" / ");
}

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

export function editedFiles(s: Pick<Session, "filesTouched">): { inside: string[]; outside: number } {
  const all = [...(s.filesTouched ?? [])].reverse();
  const inside = all.filter((f) => !/^([\/]|[A-Za-z]:)/.test(f));
  return { inside, outside: all.length - inside.length };
}

/** The list with its pinned sessions first, each part in the order it was in. */
export const pinnedFirst = <T extends Pick<Session, "pinned">>(list: readonly T[]): T[] => [
  ...list.filter((s) => s.pinned),
  ...list.filter((s) => !s.pinned),
];

/** Waiting sessions, the one that has waited longest first, as the phone's
 * Needs you lists them. */
/** Waits for you: at a prompt, or limited and asking where to go on. As its dot and the Waiting group say. */
const waits = (s: Pick<Session, "state">) => s.state === "waiting" || s.state === "limited";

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

/**
 * The sessions as the command box offers them to switch to: those waiting
 * first, then the ones shown most recently, newest first, then the rest in
 * the list's order. The one on screen, already there, comes last.
 */
export function switchOrder(sessions: Session[], recent: readonly string[], current: string | undefined): Session[] {
  const asking = waiting(sessions).filter((s) => s.id !== current);
  const byId = new Map(sessions.map((s) => [s.id, s]));
  const seen = recent.flatMap((id) => (id !== current && byId.has(id) && !asking.includes(byId.get(id)!) ? [byId.get(id)!] : []));
  const rest = sessions.filter((s) => s.id !== current && !asking.includes(s) && !seen.includes(s));
  return [...asking, ...seen, ...rest, ...sessions.filter((s) => s.id === current)];
}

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

/** The state groups, in the order the list shows them: what needs you first. */
export const stateGroupNames = { waiting: "Waiting", working: "Working", idle: "Idle", finished: "Finished" } as const;
export type StateGroup = keyof typeof stateGroupNames;

/** The state group a session is in: an idle or unknown one is Idle. */
export const stateGroupOf = (s: Pick<Session, "state"> & Partial<Pick<Session, "resuming">>): StateGroup => filterOf(s) ?? "idle";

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

/** The prompt queued once text is asked for: after what was queued already, which is kept. */
export const askText = (queued: string | undefined, text: string) => (queued ? `${queued}\n\n${text.trim()}` : text.trim());

/** A queued prompt waits for Claude's prompt, so it helps while Claude is not at it: starting, working or asking. */
export const queueHelps = (s: Pick<Session, "state">) => s.state !== "idle" && s.state !== "finished";

/** How often waited times move, on the desk's rows, Needs you and the phone's list alike. */
export const waitedEvery = 10_000;

export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86_400) return `${Math.round(s / 3600)} h`;
  return `${Math.round(s / 86_400)} d`;
}

export function needsLine(s: Session): string {
  if (s.waitingFor === "question") return "Asked a question";
  if (s.waitingFor === "plan") return "Wants a plan approved";
  if (s.waitingFor === "spawn") return "Wants to start a helper";
  if (s.waitingFor === "startup") return "Asks something in its pane before it starts";
  if (s.waitingFor === "permission" && s.tool) return `Wants to use ${s.tool}`;
  return "Waiting";
}

/** Why git would not take this as a new branch name, or undefined. */
export function branchError(name: string, existing: string[]): string | undefined {
  if (name === "") return "Name the branch";
  if (existing.includes(name)) return "A branch with this name already exists";
  const bad = /[\x00-\x20~^:?*[\\\x7f]|\.\.|@\{|\/\/|^[-/.]|[/.]$|\.lock($|\/)|\/\./;
  return bad.test(name) || name === "@" ? "Git does not allow this branch name" : undefined;
}

/** The branch a new worktree is offered: session-1, or the first session-n no branch has. */
export function nextSessionBranch(existing: readonly string[]): string {
  const taken = new Set(existing);
  let n = 1;
  while (taken.has(`session-${n}`)) n++;
  return `session-${n}`;
}

export const imageTypes = ["image/png", "image/jpeg", "image/gif", "image/webp"];

export function imageError(file: { name: string; type: string; size: number }, limit: number): string | undefined {
  if (imageTypes.includes(file.type) && file.size <= limit) return undefined;
  return `${file.name}: only PNG, JPEG, GIF and WebP up to ${limit >> 20} MB`;
}

export const models = [
  { value: "", label: "Claude's own default" },
  { value: "opus", label: "opus" },
  { value: "sonnet", label: "sonnet" },
  { value: "haiku", label: "haiku" },
];

/** The permission modes a session can start in. Empty passes none: the
 * user's setting. bypassPermissions is left out on purpose. */
export const permissionModes = [
  { value: "", label: "Your setting (recommended)" },
  { value: "default", label: "Ask first (default)" },
  { value: "acceptEdits", label: "Accept edits (acceptEdits)" },
  { value: "plan", label: "Plan first (plan)" },
  { value: "auto", label: "Automatic check (auto)" },
  { value: "dontAsk", label: "Don't ask (dontAsk)" },
];

// As Claude Code describes its modes: default prompts for what its settings
// do not allow, acceptEdits takes file edits without asking, plan runs no
// tool that changes anything, auto has a model approve or deny what would
// ask, and dontAsk denies what is not allowed already.
const modeHints: Record<string, string> = {
  "": "Starts as your Claude Code settings say. With nothing set there, Claude asks you before edits and commands they do not already allow.",
  default: "Asks you before edits and commands your settings do not already allow.",
  acceptEdits: "Edits files without asking, and asks before commands your settings do not already allow.",
  plan: "Reads and plans, and changes nothing until you accept the plan.",
  auto: "A model checks each action that would ask you, and allows or blocks it in your place.",
  dontAsk: "Uses only what your settings allow, and refuses the rest without asking.",
};

/** What the closed Options line says: the choices that are not the
 * defaults, or "defaults". */
export function optionsLine(o: { model: string; provider?: string | undefined; role?: string | undefined; mode: string; effort: string }): string {
  const set = [o.provider && `on ${o.provider}`, o.model, o.role, o.mode, o.effort && `${o.effort} effort`].filter(Boolean);
  return set.length ? set.join(", ") : "defaults";
}

/** What a permission mode lets Claude do, in a line. */
export const modeHint = (mode: string): string | undefined => modeHints[mode];

/**
 * Why a session in a repository with nothing committed yet has no worktree:
 * one starts from a commit, and from none it would hold none of the files.
 */
export const noCommitText = "Nothing is committed yet, so the session works in the project folder: a new worktree starts from a commit and would have none of the files. Commit them first to give sessions worktrees of their own.";

/** Whether a new session can have a worktree of its own: the repository has a commit to start it from. */
export const canBranch = (status: unknown): boolean => typeof status === "object" && status !== null && !!(status as { head?: string }).head;

/** Why a session in a folder that is not a git repository has no branch of its own. */
export const notGitText = "This folder is not a git repository, so sessions share it and get no branch or worktree of their own.";

/** What Effort is, where it is chosen for a new session. */
export const effortHint = "How much Claude thinks before it acts. Higher is slower and uses more of your usage. Your setting is Claude Code's own.";

/** The values of claude's --effort. Empty passes none: the user's setting. */
export const efforts = [
  { value: "", label: "Your setting" },
  { value: "low", label: "low" },
  { value: "medium", label: "medium" },
  { value: "high", label: "high" },
  { value: "xhigh", label: "xhigh" },
  { value: "max", label: "max" },
];

/** The models to choose from, with the one already set even if it is not listed. */
export const modelOptions = (current = "") => (models.some((m) => m.value === current) ? models : [...models, { value: current, label: current }]);

/** How to install Claude Code. */
export const setupURL = "https://code.claude.com/docs/en/setup";

/** The size a terminal starts at, before the window that shows it sizes it. */
export const termSize = { cols: 80, rows: 24 };

/**
 * Sessions whose project is not open, by project. Closing a project can leave
 * its sessions running. Nothing is counted until the projects are known.
 */
export function otherFolders(sessions: readonly Session[], projects: readonly { id: string }[] | undefined): { projectId: string; list: Session[] }[] {
  if (!projects) return [];
  const out = new Map<string, Session[]>();
  for (const s of sessions) if (!projects.some((p) => p.id === s.projectId)) out.set(s.projectId, [...(out.get(s.projectId) ?? []), s]);
  return [...out].map(([projectId, list]) => ({ projectId, list }));
}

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

/** How many sessions each state filter shows. */
export function stateCounts(sessions: readonly (Pick<Session, "state"> & Partial<Pick<Session, "resuming">>)[]): Record<StateFilter, number> {
  const n = { all: sessions.length, waiting: 0, working: 0, finished: 0 };
  for (const s of sessions) {
    const f = filterOf(s);
    if (f) n[f]++;
  }
  return n;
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

/** The sessions End finished... ends: those whose turn ended, not those still at work or never prompted. */
export const endable = (list: readonly Session[]): Session[] => list.filter((s) => s.state === "finished");
