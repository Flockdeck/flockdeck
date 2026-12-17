// What a session list says about sessions.
import type { Session, SessionStats } from "../../../proto/ts/proto.ts";
import { plural, visible } from "../app/text.ts";
import { isScratch } from "../scratch/model.ts";
import { checkoutName, filterOf, waiting, type StateFilter } from "./order.ts";
// The entry needs these, and takes them from order.ts alone.
export { checkoutName, pinnedFirst, waiting, waitingCount, waitingText, nextWaiting, sessionGroups, stateGroupNames, stateGroupOf, stateGroups, listOrder, nextSession, needsLine, termSize, mayMoveGit, filterOf, withHelpers } from "./order.ts";
export type { Grouping, StateGroup, StateFilter } from "./order.ts";
// The phone's list needs these, and takes them from row.ts alone.
import { mayBeStuck, stateLine } from "./row.ts";
export { dot, mayBeStuck, stateLine, branchTitle, editedPath, waitedEvery, ago, filterFrom, shownText, sessionMatches } from "./row.ts";
export type { Dot } from "./row.ts";

/** What a session about to be started again by the host says in place of its terminal. */
export const resumingText = "Flockdeck is starting this session again. It resumes its conversation.";

/** What a session marked as maybe stuck says beside End and Restart. */
export const stuckText = "Claude has written nothing, sent no events and used no CPU for several minutes. Restart resumes its conversation.";

/** The state in words. The dot is never the only way it is told. */
/**
 * What a screen reader hears of a session's state as it changes: the state
 * line, without the tool a working session is running, which changes with
 * every step and would be read out each time.
 */
export const heardState = (s: Session): string => (s.state === "working" && !s.resuming && !mayBeStuck(s) ? "working" : stateLine(s));

export function processLine(s: SessionStats): string {
  const cpu = s.cpuPercent === undefined ? "" : `CPU ${Math.round(s.cpuPercent)}%, `;
  return `${cpu}memory ${Math.round(s.memory / (1 << 20))} MB, ${plural(s.processes, "process", "processes")}`;
}

/** A file's breadcrumb. One from a worktree names it, so it does not read as the project folder's copy. */
export function crumbPath(project: { name: string; root: string } | undefined, checkout: string, path: string): string {
  const worktree = isScratch(checkout) ? "Scratches" : checkout && checkout !== project?.root ? checkoutName({ checkout }) : undefined;
  return [project?.name, worktree, ...path.split("/").map(visible)].filter(Boolean).join(" / ");
}

export function editedFiles(s: Pick<Session, "filesTouched">): { inside: string[]; outside: number } {
  const all = [...(s.filesTouched ?? [])].reverse();
  const inside = all.filter((f) => !/^([\/]|[A-Za-z]:)/.test(f));
  return { inside, outside: all.length - inside.length };
}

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

/** The prompt queued once text is asked for: after what was queued already, which is kept. */
export const askText = (queued: string | undefined, text: string) => (queued ? `${queued}\n\n${text.trim()}` : text.trim());

/** A queued prompt waits for Claude's prompt, so it helps while Claude is not at it: starting, working or asking. */
export const queueHelps = (s: Pick<Session, "state">) => s.state !== "idle" && s.state !== "finished";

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

// The names the host takes for each type: it goes by the name, then checks the bytes.
const typeNames: Record<string, string[]> = { "image/png": [".png"], "image/jpeg": [".jpg", ".jpeg"], "image/gif": [".gif"], "image/webp": [".webp"] };

/**
 * The name an image is uploaded with: its own, or with its type's ending when
 * the name says another, so that a JPEG named .jfif, as Windows saves one, or
 * an iPhone photo still named .HEIC once turned into JPEG, is taken.
 */
export function uploadName(file: { name: string; type: string }): string {
  const names = typeNames[file.type];
  if (!names || names.some((n) => file.name.toLowerCase().endsWith(n))) return file.name;
  const dot = file.name.lastIndexOf(".");
  return (dot > 0 ? file.name.slice(0, dot) : file.name || "image") + names[0];
}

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

/** A permission mode by the name New session gives it; "" is the person's own setting, and a mode it does not offer keeps Claude Code's name. */
export const modeName = (mode: string | undefined): string => (mode ? (permissionModes.find((m) => m.value === mode)?.label ?? mode) : "your setting");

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
 * defaults, or with none, that the session starts as your settings say. */
export function optionsLine(o: { model: string; provider?: string | undefined; role?: string | undefined; mode: string; effort: string }): string {
  const set = [o.provider && `on ${o.provider}`, o.model, o.role, o.mode, o.effort && `${o.effort} effort`].filter(Boolean);
  return set.length ? set.join(", ") : "your settings";
}

/** What a permission mode lets Claude do, in a line. */
export const modeHint = (mode: string): string | undefined => modeHints[mode];

/**
 * Why a session in a repository with nothing committed yet has no worktree:
 * one starts from a commit, and from none it would hold none of the files.
 */
export const noCommitText = (where: string) =>
  `Nothing is committed yet, so the session works in the project folder: a new worktree starts from a commit and would have none of the files. Commit them first, in ${where}, to give sessions worktrees of their own.`;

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

/** How many sessions each state filter shows. */
export function stateCounts(sessions: readonly (Pick<Session, "state"> & Partial<Pick<Session, "resuming">>)[]): Record<StateFilter, number> {
  const n = { all: sessions.length, waiting: 0, working: 0, finished: 0 };
  for (const s of sessions) {
    const f = filterOf(s);
    if (f) n[f]++;
  }
  return n;
}

/** The sessions End finished... ends: those whose turn ended, not those still at work or never prompted. */
/** The sessions End finished takes: those whose turn has ended, and those whose Claude has exited, which only leave the list. */
export const endable = (list: readonly Session[]): Session[] => list.filter((s) => s.state === "finished" || s.state === "exited");

// What only a session's own row shows, and changes while it works: the tool,
// the files it writes and when its state began. The list around the rows
// reads them only to search, through stateLine.
const rowOnly = new Set<string>(["tool", "filesTouched", "writes", "stateSince", "background"]);
const keys = new WeakMap<readonly Session[], { query: boolean; key: string }>();

/**
 * What a session list draws around its rows, in a string: it changes when a
 * session comes or goes, moves group or state, or is renamed, and not when a
 * session only changes its tool or writes. With a search typed, what the
 * search reads counts too. Kept for each list, as it is asked on every change
 * to the window's state.
 */
export function listKey(sessions: readonly Session[] | undefined, searched: boolean): string | undefined {
  if (!sessions) return undefined;
  const kept = keys.get(sessions);
  if (kept?.query === searched) return kept.key;
  const key = sessions.map((s) => JSON.stringify(Object.entries(s).filter(([k]) => !rowOnly.has(k))) + (searched ? stateLine(s) : "")).join("\n");
  keys.set(sessions, { query: searched, key });
  return key;
}

const indexes = new WeakMap<readonly Session[], Map<string, Session>>();

/** The sessions by id, kept for each list. */
export function sessionsById(sessions: readonly Session[] | undefined): ReadonlyMap<string, Session> {
  if (!sessions) return new Map();
  let index = indexes.get(sessions);
  if (!index) indexes.set(sessions, (index = new Map(sessions.map((s) => [s.id, s]))));
  return index;
}
