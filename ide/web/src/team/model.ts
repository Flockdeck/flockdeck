// The tree of a project's team: who started whom.
import type { Helper, Session, SessionState, TeamState } from "../../../proto/ts/proto.ts";
import { nameList, plural } from "../app/text.ts";
import { stateLine } from "../sessions/model.ts";
import { mayBeStuck } from "../sessions/order.ts";
import { shallowEqual } from "../app/store.ts";

export interface Node {
  id: string;
  name: string;
  roleId?: string | undefined;
  state: SessionState | "finished";
  depth: number;
  /** Answers its parent has not been given yet. */
  unread: number;
  /** It has an answer stored. */
  finished: boolean;
  /** Its session is still listed, so a tab can be opened on it. */
  open: boolean;
  /** The state in words, with the tool it is using; none once it has ended. */
  doing?: string | undefined;
  /** It has worked on one step for long enough that it may be stuck. */
  stuck?: boolean;
  /** How many files its session has edited. */
  files: number;
  /** The folder it works in, whose branch is its work; "" for the project folder. */
  checkout: string;
  /** A helper in a worktree set: the worktree of each repository, in its checkout. */
  worktrees: string[];
  /** The names of its helpers still at work, whose answers it waits on. */
  waitingOn: string[];
  /** How many of its helpers run, each holding one of its places. */
  running: number;
  /** Its helpers that answered and still run: ending one frees its place. */
  holding: { id: string; name: string }[];
  /** What a session that can start no more helpers is told: "" while it can. */
  places: string;
}

/** The helper limits the host tells, from minor 14: before, its fixed ones. */
export type Limits = Partial<Pick<TeamState, "perSession" | "onComputer">>;
const limitsBefore14 = { perSession: 4, onComputer: 8 };

/**
 * Sessions that started helpers or were started by one, parents before their
 * helpers. A helper whose session has ended stays, from what the host kept.
 */
export function tree(sessions: Session[], helpers: Helper[], projectId: string, limits: Limits = {}): Node[] {
  const live = new Set(sessions.filter((s) => s.state !== "exited").map((s) => s.id));
  // Helpers of every project count against the computer's limit.
  const onComputer = helpers.filter((h) => live.has(h.sessionId)).length;
  const mine = new Map(sessions.filter((s) => s.projectId === projectId).map((s) => [s.id, s]));
  const all = new Map<string, { parent: string; node: Omit<Node, "depth" | "unread" | "waitingOn" | "running" | "holding" | "places"> }>();
  for (const s of mine.values()) {
    all.set(s.id, { parent: s.parentId ?? "", node: { id: s.id, name: s.name, roleId: s.roleId, state: s.state, finished: false, open: true, worktrees: [], ...seen(s) } });
  }
  for (const h of helpers) {
    const s = mine.get(h.sessionId);
    if (!s && !mine.has(h.parentId)) continue;
    const state = !s ? "exited" : h.state === "unknown" ? "unknown" : s.state;
    all.set(h.sessionId, {
      parent: h.parentId,
      node: { id: h.sessionId, name: s?.name ?? h.name, roleId: s?.roleId, state, finished: h.finished, open: !!s, worktrees: h.worktrees ?? [], ...(s ? { ...seen(s), ...(state === "unknown" && { doing: undefined }) } : { files: 0, checkout: h.checkout ?? "" }) },
    });
  }
  // A manager closed while its helpers run is kept as a node: they stay under it, and
  // what they answer it, which the host keeps, can still be read there.
  for (const h of helpers) {
    if (!all.has(h.parentId) && mine.has(h.sessionId))
      all.set(h.parentId, { parent: "", node: { id: h.parentId, name: closedParentName, state: "exited", finished: false, open: false, worktrees: [], files: 0, checkout: "" } });
  }
  const children = new Map<string, string[]>();
  for (const [id, x] of all) {
    const parent = all.has(x.parent) ? x.parent : "";
    children.set(parent, [...(children.get(parent) ?? []), id]);
  }
  const unread = (id: string) => helpers.filter((h) => h.parentId === id && h.finished && !h.readByParent).length;
  // A helper is at work until its session ends or it has answered.
  const atWork = (id: string) =>
    (children.get(id) ?? []).map((c) => all.get(c)!.node).filter((n) => n.open && !n.finished && n.state !== "exited").map((n) => n.name);
  // A helper runs, and holds a place, until its session ends, answered or not.
  const running = (id: string) => (children.get(id) ?? []).map((c) => all.get(c)!.node).filter((n) => n.open && n.state !== "exited");
  const out: Node[] = [];
  const walk = (id: string, depth: number) => {
    const run = running(id);
    const holding = run.filter((n) => n.finished).map((n) => ({ id: n.id, name: n.name }));
    const node = all.get(id)!.node;
    // A helper with none of its own is told nothing of places: the machine's limit is said to those that start helpers.
    const places = node.state === "exited" || (depth > 0 && run.length === 0) ? "" : placesText({ running: run.length, holding }, onComputer, limits);
    out.push({ ...node, depth, unread: unread(id), waitingOn: atWork(id), running: run.length, holding, places });
    for (const c of children.get(id) ?? []) walk(c, depth + 1);
  };
  const team = new Set(helpers.flatMap((h) => [h.parentId, h.sessionId]));
  for (const id of children.get("") ?? []) if (team.has(id)) walk(id, 0);
  return out;
}

/** Each of projects that has a team, with the team's nodes, in the order projects are listed. */
export function projectTeams<P extends { id: string }>(sessions: Session[], helpers: Helper[], projects: readonly P[], limits: Limits = {}): { project: P; nodes: Node[] }[] {
  return projects.map((project) => ({ project, nodes: tree(sessions, helpers, project.id, limits) })).filter((t) => t.nodes.length > 0);
}

/** What a role is, where one is chosen for a new session. */
export const roleHint = "A role gives the session a briefing to start from, and says whether it may start helpers.";

/** What choosing a role that can start helpers does: it starts a team. */
export const teamStartHint = "This starts a team: the session can start helpers on branches of their own, each with your approval. It works in the project folder.";

/** The role a team starts with: the one named manager that can start helpers, else the first that can. */
export const managerOf = <R extends { name: string; maySpawn: boolean }>(roles: readonly R[]): R | undefined =>
  roles.find((r) => r.maySpawn && r.name === "manager") ?? roles.find((r) => r.maySpawn);

/** What Team calls a session that was closed while its helpers worked on. */
export const closedParentName = "A closed session";

/** What a node shows of its session as it is now. */
const seen = (s: Session) => ({ doing: s.state === "exited" ? undefined : stateLine(s), stuck: mayBeStuck(s), files: s.filesTouched?.length ?? 0, checkout: s.checkout ?? "" });

/** A set's worktree named by its repository: its path in the set's folder. */
export const worktreeName = (checkout: string, worktree: string): string =>
  (worktree.startsWith(checkout) ? worktree.slice(checkout.length).replace(/^[\\/]/, "") : worktree).replaceAll("\\", "/");

/**
 * n with its worktree: the one the host names (from minor 25), else found,
 * the worktree its result's branch is in, for an older host.
 */
export const withCheckout = <N extends Node>(n: N, found: string | undefined): N => (n.checkout === "" && found ? { ...n, checkout: found } : n);

/** A helper whose session ended with no answer stored: stopped, or it failed. */
export const stopped = (n: Node) => n.depth > 0 && n.state === "exited" && !n.finished;

/** What a stopped helper's line says. */
export const stoppedText = "stopped without an answer";

/**
 * What a session at a limit of helpers is told: its own, with which finished
 * ones to end to start another, as only an end frees a place, or else the
 * computer's, when that is the one that binds. "" below both.
 */
export function placesText(n: Pick<Node, "running" | "holding">, onComputer: number, limits: Limits): string {
  const perSession = limits.perSession ?? limitsBefore14.perSession;
  const cap = limits.onComputer ?? limitsBefore14.onComputer;
  if (n.running >= perSession) {
    const at = `${n.running} of ${perSession} helpers running, the most at once`;
    return n.holding.length ? `${at}: end ${nameList(n.holding.map((h) => h.name))}, finished, to start another` : `${at}: another starts when one is ended`;
  }
  return onComputer >= cap ? `${onComputer} of ${cap} helpers on this machine, the most at once: another starts when one is ended` : "";
}

/** What a node's line says: its role, state, what it waits on, files, where its branch stands for merging, places and cost, as far as known. */
export function nodeLine(n: Node, role: string | undefined, cost = "", merge = ""): string {
  const state = n.finished && n.state === "exited" ? "finished" : stopped(n) ? stoppedText : (n.doing ?? n.state);
  const waiting = n.unread ? `${plural(n.unread, "result")} waiting to be read` : "";
  // Who it is blocked on, while it is not working itself.
  // An ended session waits on nobody: its helpers work on, and what they answer is given it once resumed.
  const blocked = !n.waitingOn.length || n.state === "working" ? "" : n.state === "exited" ? `${nameList(n.waitingOn)} still at work, ${n.waitingOn.length === 1 ? "its answer" : "their answers"} kept for when it is resumed` : `waiting on ${nameList(n.waitingOn)}`;
  return [role, waiting || state, blocked, n.files ? `${plural(n.files, "file")} edited` : "", merge, cost, n.places].filter(Boolean).join(", ");
}

/** A finished helper's branch to review: its worktree, or one worktree of its set. */
export interface FinishedBranch {
  id: string;
  checkout: string;
  label: string;
}

/** The branches of the finished helpers, in the team's order, each worktree of a set on its own. */
export function finishedBranches(nodes: readonly Node[]): FinishedBranch[] {
  return nodes
    .filter((n) => n.depth > 0 && n.finished && n.checkout !== "")
    .flatMap((n) => (n.worktrees.length ? n.worktrees.map((w) => ({ id: n.id, checkout: w, label: `${n.name}, ${worktreeName(n.checkout, w)}` })) : [{ id: n.id, checkout: n.checkout, label: n.name }]));
}

/** The branch after the one under review, from the first when none of them is, and around from the last. */
export function nextFinished(list: readonly FinishedBranch[], reviewing: string): FinishedBranch | undefined {
  const at = list.findIndex((b) => b.checkout === reviewing);
  return list[(at + 1) % list.length];
}

/** The session that started the node id, from the depths of the walk, if any. */
export function parentOf(nodes: readonly Node[], id: string): string | undefined {
  const i = nodes.findIndex((n) => n.id === id);
  if (i < 0) return undefined;
  for (let j = i - 1; j >= 0; j--) if (nodes[j]!.depth < nodes[i]!.depth) return nodes[j]!.id;
  return undefined;
}

/** A row of the team as drawn: a node, or the fold that holds a session's ended helpers. */
export type TeamRow<N extends Node = Node> = { node: N } | { fold: { parent: string; depth: number; count: number; open: boolean } };

/** With this many ended helpers or more under one session, they are folded into a row. */
export const foldFrom = 3;

/**
 * The nodes as drawn: under each session, the helpers whose sessions are
 * still open, in the order they started, then its ended helpers, which fold
 * into one row once there are foldFrom of them unless open names the
 * session. A helper with helpers of its own is never folded. Nothing moves as
 * a helper's state changes, only once it ends.
 */
export function teamRows<N extends Node>(nodes: readonly N[], open: ReadonlySet<string>): TeamRow<N>[] {
  // Each node with the nodes under it, from the depths of the walk.
  type Item = { n: N; kids: Item[] };
  const roots: Item[] = [];
  const stack: Item[] = [];
  for (const n of nodes) {
    const item = { n, kids: [] };
    while (stack.length > n.depth) stack.pop();
    (stack.at(-1)?.kids ?? roots).push(item);
    stack.push(item);
  }
  const ended = (i: Item) => !i.n.open && i.kids.length === 0;
  const out: TeamRow<N>[] = [];
  const walk = (i: Item) => {
    out.push({ node: i.n });
    const kids = [...i.kids.filter((k) => !ended(k)), ...i.kids.filter(ended)];
    const gone = kids.filter(ended);
    const folds = gone.length >= foldFrom;
    const shut = folds && !open.has(i.n.id);
    for (const k of shut ? kids.filter((k) => !ended(k)) : kids) walk(k);
    // Open, the row stays after them, to fold them again.
    if (folds) out.push({ fold: { parent: i.n.id, depth: i.n.depth + 1, count: gone.length, open: !shut } });
  };
  roots.forEach(walk);
  return out;
}

/**
 * What the team's helpers are doing, in a line: "12 helpers: 2 waiting, 1 may
 * be stuck, 5 working, 4 finished, 1 stopped". Each helper is counted once,
 * those that need the person first: one out of usage waits on them too.
 */
export function teamSummary(nodes: readonly Node[]): string {
  const helpers = nodes.filter((n) => n.depth > 0);
  if (helpers.length === 0) return "";
  const count = (f: (n: Node) => boolean) => helpers.filter(f).length;
  const done = (n: Node) => n.finished || n.state === "finished";
  const parts = [
    [count((n) => !done(n) && (n.state === "waiting" || n.state === "limited")), "waiting"],
    [count((n) => !done(n) && !!n.stuck), "may be stuck"],
    [count((n) => !done(n) && !n.stuck && (n.state === "working" || n.state === "starting")), "working"],
    // Its turn over with no answer given: it waits for a message.
    [count((n) => !done(n) && n.state === "idle"), "idle"],
    [count(done), "finished"],
    [count(stopped), "stopped"],
  ] as const;
  const said = parts.filter(([n]) => n > 0).map(([n, w]) => `${n} ${w}`);
  return `${plural(helpers.length, "helper")}${said.length ? `: ${said.join(", ")}` : ""}`;
}

// A node's lists are made anew on each read, so they are compared by what
// they hold, item by item: any list, so that one added to Node is too.
const sameValue = (a: unknown, b: unknown) =>
  Array.isArray(a) && Array.isArray(b) ? a.length === b.length && a.every((x, i) => shallowEqual(x, b[i])) : Object.is(a, b);
const sameNode = (a: Node, b: Node) => {
  const keys = Object.keys(a) as (keyof Node)[];
  return keys.length === Object.keys(b).length && keys.every((k) => sameValue(a[k], b[k]));
};

/** Whether two reads of a team's nodes draw the same, for a view selecting them from the window's state. */
export const sameNodes = <N extends Node>(a: readonly N[], b: readonly N[]) => a.length === b.length && a.every((n, i) => sameNode(n, b[i]!));
