// The conflict forecast: which working trees git predicts will conflict with
// another, or with the project folder's branch. It is read once for the window
// and shown where sessions are watched: on a session's row, in the status bar
// and on the Worktrees page.
import type { Overlap, Session, WorktreeList } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import { createStore } from "../app/store.ts";
import { plural, visible } from "../app/text.ts";
import { errorText } from "../app/errors.ts";
import { coalesce, followGap, type Coalesced } from "../app/reads.ts";
import { checkoutName } from "../sessions/model.ts";
import { folderKey } from "../repos/repos.ts";

/** Another working tree that one is predicted to conflict with, and in which files. */
export interface Clash {
  other: string;
  name: string;
  files: string[];
}

/** The working tree a checkout is: the project folder's for "", when it is one repository's. */
function treeOf(list: WorktreeList, checkout: string): string | undefined {
  if (checkout !== "") return checkout;
  const mains = list.worktrees.filter((w) => w.main);
  return mains.length === 1 ? mains[0]!.path : undefined;
}

/** The lists of several repositories' trees as one: their paths are whole, so none is taken for another's. */
export const joinLists = (lists: readonly WorktreeList[]): WorktreeList => ({
  worktrees: lists.flatMap((l) => l.worktrees),
  overlaps: lists.flatMap((l) => l.overlaps),
  order: lists.flatMap((l) => l.order),
});

/** A tree as the forecast names it: by its branch, or else its folder. */
const treeName = (list: WorktreeList, path: string) => visible(list.worktrees.find((w) => w.path === path)?.branch || checkoutName({ checkout: path }));

/** The trees the checkout's tree is predicted to conflict with. */
export function clashesOf(list: WorktreeList | undefined, checkout: string): Clash[] {
  const at = list && treeOf(list, checkout);
  if (!list || !at) return [];
  const name = (path: string) => treeName(list, path);
  return list.overlaps
    .filter((o) => o.conflicts?.length && (o.a === at || o.b === at))
    .map((o) => {
      const other = o.a === at ? o.b : o.a;
      return { other, name: name(other), files: o.conflicts! };
    });
}

/** What a session's mark says: which trees, and in how many files each. */
export function clashText(clashes: readonly Clash[]): string {
  const each = clashes.map((c) => `${c.name} in ${plural(c.files.length, "file")}`);
  const all = each.length > 1 ? `${each.slice(0, -1).join(", ")} and ${each.at(-1)}` : (each[0] ?? "");
  return `Predicted to conflict with ${all}.`;
}

/** What a session's tree is predicted to conflict with, from the window's forecast; none for an ended session. */
export function sessionClashes(f: ForecastState, s: Pick<Session, "projectId" | "checkout" | "state">): Clash[] {
  return s.state === "exited" || f.projectId !== s.projectId ? [] : clashesOf(f.list, s.checkout);
}

/** The pairs of trees predicted to conflict in after that were not in before; none for a first read. */
export function newClashes(before: WorktreeList | undefined, after: WorktreeList): Overlap[] {
  if (!before) return [];
  const pair = (o: Overlap) => [o.a, o.b].sort().join("\0");
  const known = new Set(before.overlaps.filter((o) => o.conflicts?.length).map(pair));
  return after.overlaps.filter((o) => o.conflicts?.length && !known.has(pair(o)));
}

/** The notice of new clashes: which trees, in which files, and what keeps them apart. */
export function newClashText(list: WorktreeList, clashes: readonly Overlap[]): string {
  const name = (path: string) => treeName(list, path);
  const files = (o: Overlap) => {
    const shown = o.conflicts!.slice(0, 3).map(visible).join(", ");
    return o.conflicts!.length > 3 ? `${shown} and ${o.conflicts!.length - 3} more` : shown;
  };
  const each = clashes.map((o, i) => `${name(o.a)} and ${name(o.b)}${i === 0 ? " are now predicted to conflict" : ""} in ${files(o)}`);
  const all = each.length > 1 ? `${each.slice(0, -1).join(", ")}, and ${each.at(-1)}` : (each[0] ?? "");
  // With the project folder's branch, as once another worktree is merged into
  // it, there is no merging that one first: the worktree is rebased onto it.
  const main = (path: string) => !!list.worktrees.find((w) => w.path === path)?.main;
  const onMain = clashes.every((o) => main(o.a) !== main(o.b));
  if (onMain) {
    const behind = [...new Set(clashes.map((o) => name(main(o.a) ? o.b : o.a)))];
    const base = [...new Set(clashes.map((o) => name(main(o.a) ? o.a : o.b)))];
    const who = behind.length === 1 ? behind[0]! : "each worktree";
    return `${all}. Rebase ${who} onto ${base.length === 1 ? base[0] : "its project branch"} to resolve them in ${behind.length === 1 ? "its" : "its own"} worktree, before it merges.`;
  }
  return `${all}. Merging one first and rebasing the other keeps them apart.`;
}

/** How many pairs of trees are predicted to conflict. */
export const clashCount = (list: WorktreeList | undefined): number => list?.overlaps.filter((o) => o.conflicts?.length).length ?? 0;

/** What the forecast needs from the window. */
export interface ForecastWindow {
  readonly transport: Pick<Transport, "call">;
  watchOnly(): boolean;
  /** The machine's name, for an error on it. */
  machine(): string;
  /** In a project folder that holds repositories, their paths in it. */
  repos(): string[] | undefined;
}

/** Where something changed: a repository of the project folder, or folders, such as those of changed files. */
export interface ForecastWhere {
  repo?: string | undefined;
  folders?: readonly string[] | undefined;
}

/** How many repositories' trees are read at once. */
export const forecastReadsAtOnce = 4;

export interface ForecastState {
  projectId?: string | undefined;
  list?: WorktreeList | undefined;
  error?: string | undefined;
}

/**
 * The project's worktrees and their forecast. One read at a time: a read asked
 * for during one follows it. Changes to files ask for one at most once a gap,
 * as a read compares every tree.
 *
 * In a project folder of repositories each repository's trees are read on
 * their own, and a change reads again only the repositories whose trees it is
 * in: a file changed in one of 30 read all 30, each running git a few times.
 */
export class Forecast {
  readonly store = createStore<ForecastState>({});
  #w: ForecastWindow;
  #now: () => number;
  #gap: number;
  #busy = false;
  #again = false;
  #last = -Infinity;
  #timer: ReturnType<typeof setTimeout> | undefined;
  // Git's events, and file changes once their gap is up, read once for a burst.
  #events: Coalesced;
  // Each repository's trees as last read, by its path in the project folder:
  // "" for a project that is one.
  #lists = new Map<string, WorktreeList>();
  // What the next read reads: every repository, or those something changed in.
  #want: Set<string> | "all" = "all";

  constructor(w: ForecastWindow, gap = 10_000, now = () => Date.now()) {
    this.#w = w;
    this.#gap = gap;
    this.#now = now;
    this.#events = coalesce(() => this.#read(this.store.get().projectId), followGap, now);
  }

  /** Reads it after a change git reported in the project, where it says, once for a burst of them. */
  changed(projectId: string, where?: ForecastWhere): void {
    if (projectId !== this.store.get().projectId) return void this.load(projectId);
    this.#mark(this.#reposAt(where));
    this.#events.soon();
  }

  /** Reads the forecast of the project, every repository of it, now or after the read under way. */
  load(projectId: string | undefined): Promise<void> {
    this.#want = "all";
    return this.#read(projectId);
  }

  async #read(projectId: string | undefined): Promise<void> {
    if (projectId !== this.store.get().projectId) {
      this.store.set({ projectId, list: undefined, error: undefined });
      this.#lists.clear();
      this.#want = "all";
    }
    if (!projectId || this.#w.watchOnly()) return;
    if (this.#busy) {
      this.#again = true;
      return;
    }
    this.#busy = true;
    try {
      do {
        this.#again = false;
        this.#last = this.#now();
        const asked = this.store.get().projectId;
        if (!asked) break;
        const keys = this.#w.repos() ?? [""];
        for (const k of [...this.#lists.keys()]) if (!keys.includes(k)) this.#lists.delete(k);
        const want = this.#want;
        this.#want = new Set();
        const stale = keys.filter((k) => want === "all" || want.has(k) || !this.#lists.has(k));
        let error: string | undefined;
        await eachAtMost(stale, forecastReadsAtOnce, async (repo) => {
          try {
            const list = await this.#w.transport.call("vcs.worktrees.list", repo ? { projectId: asked, repo } : { projectId: asked });
            if (this.store.get().projectId === asked) this.#lists.set(repo, list);
          } catch (e) {
            error = errorText(e, this.#w.machine());
            this.#mark(new Set([repo])); // read again with the next change
          }
        });
        if (this.store.get().projectId !== asked) continue;
        if (error !== undefined) this.store.set({ error });
        else if (stale.length > 0 || !this.store.get().list) {
          this.store.set({ list: joinLists(keys.flatMap((k) => this.#lists.get(k) ?? [])), error: undefined });
        }
      } while (this.#again);
    } finally {
      this.#busy = false;
    }
  }

  /**
   * Reads it after files changed: at once if the last read is a gap ago, else
   * when it is. Given where they changed, only the repositories whose trees
   * hold one are read, and none when no tree does.
   */
  soon(where?: ForecastWhere): void {
    const repos = this.#reposAt(where);
    if (repos !== "all" && repos.size === 0) return;
    this.#mark(repos);
    if (this.#timer !== undefined) return;
    const wait = Math.max(0, this.#last + this.#gap - this.#now());
    if (wait === 0) return this.#events.soon();
    this.#timer = setTimeout(() => {
      this.#timer = undefined;
      this.#events.soon();
    }, wait);
  }

  /** The repositories where says, from their trees as last read; every one when that cannot be told. */
  #reposAt(where: ForecastWhere | undefined): Set<string> | "all" {
    if (where?.repo) return new Set([where.repo]);
    const folders = where?.folders?.map(folderKey);
    if (!folders?.length || this.#lists.size === 0) return "all";
    const hit = new Set<string>();
    for (const [repo, list] of this.#lists) {
      const trees = list.worktrees.map((w) => folderKey(w.path));
      if (folders.some((f) => trees.some((t) => f === t || f.startsWith(t + "/")))) hit.add(repo);
    }
    return hit;
  }

  #mark(repos: Set<string> | "all"): void {
    if (repos === "all" || this.#want === "all") this.#want = "all";
    else for (const r of repos) this.#want.add(r);
  }

  dispose(): void {
    clearTimeout(this.#timer);
    this.#events.stop();
  }
}

/** Calls f for each of items, at most n at once. */
async function eachAtMost<T>(items: readonly T[], n: number, f: (item: T) => Promise<void>): Promise<void> {
  let next = 0;
  const worker = async () => {
    while (next < items.length) await f(items[next++]!);
  };
  await Promise.all(Array.from({ length: Math.min(n, items.length) }, worker));
}
