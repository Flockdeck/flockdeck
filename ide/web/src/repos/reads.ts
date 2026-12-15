// The git status of each repository of a project folder that holds several,
// for Changes to show them all, grouped. A status costs the host a git run
// per repository, so they are read a few at a time, the one git works on and
// those changed most recently first, and each is shown as it comes. After
// that only a repository something changed in is read again; one that is
// collapsed waits until it is opened.
import type { CheckoutParams, Repo, StatusResult } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import type { Store } from "../app/store.ts";
import { withDetail } from "../app/errors.ts";
import { repoAtFolder, repoFolder, repoOfPath, severalRepos } from "./repos.ts";

/** What is known of one repository's status. */
export interface RepoRead {
  status?: StatusResult;
  error?: string;
  /** A read is under way. */
  reading?: boolean;
  /** Something changed in it since it was read. */
  stale?: boolean;
}

export interface RepoReadsState {
  projectId: string | undefined;
  repos: Repo[] | undefined;
  /** The repository git works on. */
  repo: string;
  repoStatus: Readonly<Record<string, RepoRead>>;
  collapsedRepos: ReadonlySet<string>;
}

export interface RepoReadsWindow {
  readonly store: Store<RepoReadsState>;
  readonly transport: Pick<Transport, "call">;
  /** The project folder. */
  root(): string;
  /** Whether the statuses are on screen, so that a change is read at once. */
  shown(): boolean;
  /** Told each status read. */
  read(repo: string, status: StatusResult): void;
  /** The host's name, as a fault on it is said; "the host" without one. */
  machine?(): string;
}

/** Whether a repository's status is to be read when it is shown: never read, changed since, or its last read failed. */
export const wantsRead = (known: RepoRead | undefined): boolean => !known || !!known.stale || known.error !== undefined;

/** How many statuses are read at once. */
export const readsAtOnce = 2;

export class RepoReads {
  #w: RepoReadsWindow;
  #wanted = new Set<string>();
  // The repositories being read. One is read again only once its read is
  // answered, so an answer never replaces a newer one.
  #reading = new Set<string>();
  // When each repository last changed, by a counter: higher is newer.
  #touched = new Map<string, number>();
  #tick = 0;

  constructor(w: RepoReadsWindow) {
    this.#w = w;
  }

  /** The repositories in the order they are read and shown: git's own, then the most recently changed, then as listed. */
  order(): Repo[] {
    const { repos, repo } = this.#w.store.get();
    if (!severalRepos(repos)) return [];
    const rank = (r: Repo) => (r.path === repo ? Infinity : (this.#touched.get(r.path) ?? 0));
    return [...repos].sort((a, b) => rank(b) - rank(a));
  }

  /** Reads each repository not read yet, or changed since, unless it is collapsed. */
  all(): void {
    const { repoStatus, collapsedRepos } = this.#w.store.get();
    for (const r of this.order()) {
      const known = repoStatus[r.path];
      if (wantsRead(known) && !collapsedRepos.has(r.path)) this.#wanted.add(r.path);
    }
    this.#pump();
  }

  /** Reads repo now, as when it is opened. */
  read(repo: string): void {
    this.#wanted.add(repo);
    this.#pump();
  }

  /** Something changed in repo: it is read again when on screen and open, else when it next is. */
  changed(repo: string): void {
    this.#touched.set(repo, ++this.#tick);
    this.#set(repo, { stale: true });
    const { collapsedRepos } = this.#w.store.get();
    if (this.#w.shown() && !collapsedRepos.has(repo)) this.read(repo);
  }

  /**
   * Git acted on repo (a commit, a push): it is read now even when its group
   * is closed, as its header and what Commit, Pull and Push count are its
   * status.
   */
  actedOn(repo: string): void {
    this.#touched.set(repo, ++this.#tick);
    this.#set(repo, { stale: true });
    this.read(repo);
  }

  /** Files of the project folder changed: each repository holding one changed. */
  paths(paths: readonly string[]): void {
    const { repos } = this.#w.store.get();
    if (!severalRepos(repos)) return;
    const hit = new Set<string>();
    for (const p of paths) {
      const r = repoOfPath(repos, p);
      if (r) hit.add(r.path);
    }
    hit.forEach((r) => this.changed(r));
  }

  /** git reported a change: in the repository it names, by path or by folder. */
  checkout(e: CheckoutParams): void {
    const { repos } = this.#w.store.get();
    if (!severalRepos(repos)) return;
    const repo = e.repo || repoAtFolder(repos, this.#w.root(), e.checkout ?? "")?.path;
    if (repo) this.changed(repo);
  }

  /** Drops what was read, for another project. */
  forget(): void {
    this.#wanted.clear();
    this.#touched.clear();
    this.#w.store.set({ repoStatus: {} });
  }

  /** Drops what was read of repositories no longer in the project folder: one cloned there again is read afresh. */
  keep(repos: readonly Repo[]): void {
    const listed = new Set(repos.map((r) => r.path));
    const gone = (repo: string) => !listed.has(repo);
    [...this.#wanted].filter(gone).forEach((r) => this.#wanted.delete(r));
    [...this.#touched.keys()].filter(gone).forEach((r) => this.#touched.delete(r));
    const { repoStatus } = this.#w.store.get();
    if (Object.keys(repoStatus).some(gone)) this.#w.store.set({ repoStatus: Object.fromEntries(Object.entries(repoStatus).filter(([r]) => !gone(r))) });
  }

  #set(repo: string, read: RepoRead): void {
    this.#w.store.set((s) => ({ repoStatus: { ...s.repoStatus, [repo]: { ...s.repoStatus[repo], ...read } } }));
  }

  #pump(): void {
    while (this.#reading.size < readsAtOnce) {
      // The best placed of those wanted and not being read, as the order is now.
      const ready = (repo: string) => this.#wanted.has(repo) && !this.#reading.has(repo);
      const next = this.order().find((r) => ready(r.path))?.path ?? [...this.#wanted].find(ready);
      if (next === undefined) return;
      this.#wanted.delete(next);
      void this.#read(next);
    }
  }

  async #read(repo: string): Promise<void> {
    const { projectId } = this.#w.store.get();
    if (!projectId) return;
    this.#reading.add(repo);
    this.#set(repo, { reading: true, stale: false });
    try {
      const status = await this.#w.transport.call("vcs.status", { projectId, checkout: repoFolder(this.#w.root(), repo) });
      if (this.#w.store.get().projectId !== projectId) return;
      this.#set(repo, { status, error: undefined, reading: false });
      this.#w.read(repo, status);
    } catch (e) {
      if (this.#w.store.get().projectId === projectId) this.#set(repo, { error: withDetail(e, this.#w.machine?.() ?? "the machine"), reading: false });
    } finally {
      this.#reading.delete(repo);
      this.#pump();
    }
  }
}

/** A changed file of the folder: its repository and the change, with the path the folder names it by. */
export interface RepoChange {
  repo: string;
  key: string;
  change: StatusResult["changes"][number];
}

/** A changed file's key: its path in the project folder. */
export const changeKey = (repo: string, path: string) => repo + "/" + path;

/** Each change of the repositories read, keyed by its path in the folder. */
export function repoChanges(order: readonly Repo[], reads: Readonly<Record<string, RepoRead>>): RepoChange[] {
  return order.flatMap((r) => (reads[r.path]?.status?.changes ?? []).map((change) => ({ repo: r.path, key: changeKey(r.path, change.path), change })));
}

/** Commit's label for checked files across repositories: as for one, or how many repositories it commits to. */
export const commitAllLabel = (checked: readonly RepoChange[]): string => {
  const repos = new Set(checked.map((c) => c.repo)).size;
  return repos > 1 ? `Commit to ${repos} repositories` : checked.length > 0 ? `Commit ${checked.length}` : "Commit";
};
