// The checkout's git status, and the git actions run on it.
import { steady } from "../app/steady.ts";
import type { Change, PullMode, StatusResult } from "../../../proto/ts/proto.ts";
import type { HostError, Transport } from "../net/transport.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";
import { saidByDialog } from "../app/errors.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { plural, visible } from "../app/text.ts";
import { errorText, isNotRepo, withDetail } from "../app/errors.ts";
import type { Storage } from "../app/storage.ts";
import { rememberMessage } from "./messages.ts";
import { underWay } from "../gitlog/ops.ts";
import { behindRemote } from "./GitFailure.tsx";
import { hasStaged } from "./diff.ts";
import { hostHas } from "../app/hostcaps.ts";
import { ordered } from "../app/latest.ts";
import { announce } from "../app/spoken.ts";

/** Whether the operation under way is finished by a commit, which takes everything staged: a merge, cherry-pick or revert. */
const committedWhole = (s: StatusResult): boolean => {
  const op = underWay(s);
  return op === "merge" || op === "cherry-pick" || op === "revert";
};

/**
 * Why Commit cannot be pressed now, or undefined. A merge or cherry-pick
 * resolved to our side changes nothing and is still committed, and an amend
 * may change only the message.
 */
export function commitBlocked(s: StatusResult, o: { checked: number; amending: boolean; message: string }): string | undefined {
  if (underWay(s) === "rebase") return "Continue the rebase instead";
  if (o.checked === 0 && !o.amending && !(committedWhole(s) && s.changes.length === 0)) return "No file is checked";
  if (!o.message.trim()) return "Write a commit message";
  return undefined;
}

/** Commit's label, on the desk and the phone: how many files go, or that it amends. A merge with none listed is just Commit. */
export const commitLabel = (checked: number, amending: boolean, stagedParts = false): string =>
  stagedParts
    ? amending
      ? "Amend with staged parts"
      : "Commit staged parts"
    : amending
      ? checked > 0
        ? `Amend with ${checked}`
        : "Amend"
      : checked > 0
        ? `Commit ${checked}`
        : "Commit";

/** A file with some of its changes staged and some not, which Commit staged parts takes only the staged of. */
export const partlyStaged = (c: Change): boolean => hasStaged(c) && c.worktree !== "" && c.worktree !== " " && c.worktree !== "." && c.worktree !== "?";

/**
 * How Commit goes for the checked files: of their staged parts when one is
 * partly staged and the host can (minor 11), else whole. note says, for an
 * older host, that a partly staged file goes whole.
 */
export function commitWay(checked: readonly Change[], app: Parameters<typeof hostHas>[0]): { stagedParts: boolean; note?: string } {
  const parts = checked.filter(partlyStaged);
  if (parts.length === 0) return { stagedParts: false };
  if (hostHas(app, "stagedCommit")) return { stagedParts: true };
  return {
    stagedParts: false,
    note: `${parts.length === 1 ? `${visible(parts[0]!.path)} is` : `${parts.length} checked files are`} partly staged, and Commit takes ${parts.length === 1 ? "it" : "them"} whole. To commit only the staged parts, update Flockdeck on ${app.machine}.`,
  };
}

/** What Changes says with nothing changed. */
export const noChangesText = (branch: string): string => (branch ? `No changes in ${branch}` : "No changes");

export type GitAction = "fetch" | "pull" | "push";

/** How a push or pull goes: confirm repeats a settings risk the host asked about; lease and noUpstream are vcs.push's, mode is vcs.pull's. */
export interface GitOptions {
  confirm?: string;
  lease?: string;
  noUpstream?: boolean;
  mode?: PullMode;
}

// Changes that arrive together are read once. While they keep coming, as
// when agents write, the status is read at most once every statusGap: each
// read runs git on the host. The last change is always read.
const statusDelay = 250;
const statusGap = 2000;

/** The commit being written and git's last words, as they are for a checkout just opened. */

/** What the git actions need from the window. */
export interface GitWindow {
  readonly store: Store<Pick<State, "conn" | "projectId" | "checkout" | "status" | "statusError" | "commitMessage" | "unchecked" | "amending" | "gitBusy" | "gitError" | "pushRejected" | "dialog">>;
  readonly transport: Pick<Transport, "call">;
  /** Where the messages used before are kept. */
  readonly storage: Storage;
  /** The checkout git works on: the one open, or the repository picked in a folder of several. */
  gitCheckout(): string;
  readOnly(): boolean;
  say(text: string): void;
  /** The host's name, as a fault on it is said. */
  machine(): string;
  /** Closes the tab if it is open, without asking. */
  closeTab(id: string): void;
  open(tab: Tab): void;
}

/** What a screen reader is told when a commit is made, since the box and the list empty under the focus. */
export const committedText = (files: number, amended: boolean) => (amended ? "Amended the last commit." : `Committed ${plural(files, "file")}.`);

/** What a screen reader is told when a fetch, pull or push is done: the page shows it only in the counts. */
export const ranText: Record<GitAction, string> = { fetch: "Fetched.", pull: "Pulled.", push: "Pushed." };

export class Git {
  #w: GitWindow;
  #statusTimer: ReturnType<typeof setTimeout> | undefined;
  #lastRead = -Infinity;
  // Reads of the status overlap when one is asked for while another is on its way.
  #reads = ordered();

  constructor(w: GitWindow) {
    this.#w = w;
  }

  dispose(): void {
    clearTimeout(this.#statusTimer);
  }

  /** The project and the checkout git works on. */
  #at(): { projectId: string | undefined; checkout: string } {
    return { projectId: this.#w.store.get().projectId, checkout: this.#w.gitCheckout() };
  }

  // A reply is shown only while the same checkout is open.
  #here(): () => boolean {
    const { projectId, checkout } = this.#at();
    return () => {
      const now = this.#at();
      return now.projectId === projectId && now.checkout === checkout;
    };
  }

  refreshStatusSoon(): void {
    if (this.#statusTimer !== undefined) return;
    const wait = Math.max(statusDelay, this.#lastRead + statusGap - steady());
    this.#statusTimer = setTimeout(() => void this.refreshStatus(), wait);
  }

  /**
   * The user saved, came back to the window or opened a review: a read that
   * waits is made now, and the next change is read without the gap.
   */
  statusNow(): void {
    this.#lastRead = -Infinity;
    if (this.#statusTimer !== undefined) void this.refreshStatus();
  }

  async refreshStatus(): Promise<void> {
    clearTimeout(this.#statusTimer);
    this.#statusTimer = undefined;
    this.#lastRead = steady();
    const { store, transport } = this.#w;
    const { projectId, checkout } = this.#at();
    if (!projectId) return;
    const here = this.#here();
    const take = this.#reads.ask();
    try {
      const status = await transport.call("vcs.status", { projectId, checkout });
      if (!here() || !take()) return;
      const before = store.get().status;
      store.set({ status, statusError: undefined });
      // Git's message for a merge or cherry-pick that has just stopped, so
      // Commit is ready. Only once: a message cleared by hand stays cleared.
      const began = !!underWay(status) && !(typeof before === "object" && underWay(before));
      if (began && status.mergeMessage && !store.get().commitMessage.trim()) store.set({ commitMessage: status.mergeMessage });
      if (typeof before === "object") this.#closeStaleDiffs(checkout, before, status);
    } catch (e) {
      const err = e as HostError;
      if (!here() || !take() || saidByDialog(err, store.get().conn)) return;
      // A folder outside git is an answer, and only the host's words tell it from a missing project.
      if (isNotRepo(err)) store.set({ status: "nogit", statusError: undefined });
      else store.set({ statusError: withDetail(err, this.#w.machine()) });
    }
  }

  // A diff of a change that has been committed or reverted shows nothing true.
  #closeStaleDiffs(checkout: string, before: StatusResult, now: StatusResult): void {
    const changed = new Set(now.changes.map((c) => c.path));
    for (const c of before.changes.filter((x) => !changed.has(x.path))) this.#w.closeTab(tabId({ kind: "diff", path: c.path, checkout }));
  }

  /** Fetches, pulls or pushes the checkout, and says whether it did. */
  async run(what: GitAction, opts: GitOptions = {}): Promise<boolean> {
    const { store, transport } = this.#w;
    const { projectId, checkout } = this.#at();
    const { gitBusy } = store.get();
    if (!projectId || gitBusy) return false;
    const base = { projectId, checkout };
    const here = this.#here();
    store.set({ gitBusy: what, gitError: undefined });
    let done = false;
    // A pull that stopped for conflicts says so itself.
    let stopped = false;
    try {
      if (what === "pull") {
        // With no way named, the host uses the one the project keeps; it fast-forwards when it can.
        const res = await transport.call("vcs.pull", { ...base, ...(opts.mode ? { mode: opts.mode } : {}) });
        const conflicts = res.conflicts ?? [];
        if (conflicts.length > 0 && here()) {
          stopped = true;
          this.#w.open({ kind: "conflict", path: conflicts[0]!.path, checkout: base.checkout });
          this.#w.say(`The pull stopped with ${plural(conflicts.length, "conflict")} to resolve.`);
        }
      } else await transport.call(`vcs.${what}`, what === "push" ? { ...base, ...opts } : base);
      done = true;
      if (what !== "fetch" && here()) store.set({ pushRejected: undefined });
      if (here() && !stopped) announce(ranText[what]);
    } catch (e) {
      const err = e as HostError;
      const text = withDetail(err, this.#w.machine());
      if (!here()) this.#w.say(errorText(err, this.#w.machine()));
      else if (what === "push" && err.code === "conflict" && err.detail) {
        const risk = err.detail;
        store.set({
          dialog: {
            kind: "confirm",
            title: "Push anyway?",
            text: `This repository's settings change what a push sends: ${risk}.`,
            action: "Push anyway",
            busy: "Pushing...",
            danger: true,
            run: async () => {
              if (here()) await this.run("push", { ...opts, confirm: risk });
            },
          },
        });
      } else if (what === "pull" && err.code === "conflict" && err.detail === "diverged") store.set({ dialog: { kind: "pullChoice", text: err.message } });
      // Only a push the remote refused for being behind is offered Pull, then push.
      else if (what === "push" && err.code === "git" && behindRemote(text)) store.set({ pushRejected: text });
      else store.set({ gitError: text });
    }
    store.set({ gitBusy: undefined });
    await this.refreshStatus();
    return done;
  }

  /** Takes a change's staged part out of the index. The file is not touched. */
  async unstage(c: Change): Promise<void> {
    const { store, transport } = this.#w;
    const { projectId, checkout } = this.#at();
    if (!projectId || this.#w.readOnly()) return;
    const here = this.#here();
    store.set({ gitError: undefined });
    try {
      await transport.call("vcs.unstage", { projectId, checkout, paths: c.from ? [c.from, c.path] : [c.path] });
    } catch (e) {
      if (here()) store.set({ gitError: withDetail(e, this.#w.machine()) });
    }
    await this.refreshStatus();
  }

  /** Commits these changes with the message being written. */
  /**
   * Turns amending on: the commit made next replaces the last one. Its message
   * fills the box when the box is empty.
   */
  async startAmend(): Promise<void> {
    const { store, transport } = this.#w;
    const { projectId, checkout } = this.#at();
    if (!projectId || this.#w.readOnly()) return;
    const here = this.#here();
    try {
      const last = await transport.call("vcs.lastCommit", { projectId, checkout });
      if (!here()) return;
      store.set({ amending: last, gitError: undefined });
      if (!store.get().commitMessage.trim()) store.set({ commitMessage: last.message });
    } catch (e) {
      if (here()) store.set({ gitError: withDetail(e, this.#w.machine()) });
    }
  }

  /** Turns amending off, and takes back the message it filled in if it is unchanged. */
  stopAmend(): void {
    const { store } = this.#w;
    const { amending, commitMessage } = store.get();
    store.set({ amending: undefined, commitMessage: amending && commitMessage === amending.message ? "" : commitMessage });
  }

  /** Commits checked: of their staged parts when commitWay says so, unless whole. */
  async commit(checked: Change[], whole = false): Promise<void> {
    const { store, transport, storage } = this.#w;
    const { projectId, checkout } = this.#at();
    const { commitMessage: message, status, gitBusy, amending } = store.get();
    if (!projectId || typeof status !== "object" || this.#w.readOnly() || gitBusy) return;
    if (commitBlocked(status, { checked: checked.length, amending: !!amending, message })) return;
    const here = this.#here();
    store.set({ gitBusy: "commit", gitError: undefined });
    try {
      await transport.call("vcs.commit", {
        projectId,
        checkout,
        // A rename is committed with both of its paths.
        paths: checked.flatMap((c) => (c.from ? [c.from, c.path] : [c.path])),
        message,
        // An amend replaces the commit that was shown, and no other.
        expectedHead: amending ? amending.id : status.head || undefined,
        amend: amending ? true : undefined,
        staged: !whole && commitWay(checked, { state: store.get(), machine: this.#w.machine() }).stagedParts ? true : undefined,
      });
      rememberMessage(storage, projectId, message);
      if (here()) {
        store.set({ commitMessage: "", unchecked: new Set(), amending: undefined });
        // The box and the list empty under the focus: a screen reader is told why.
        announce(committedText(checked.length, !!amending));
      }
    } catch (e) {
      const err = e as HostError;
      const text =
        err.code === "conflict"
          ? amending
            ? "The branch moved since amending began. Turn Amend off and on to amend the commit now last."
            : "The branch moved since it was shown. Check the changes and commit again."
          : withDetail(err, this.#w.machine());
      if (here()) store.set({ gitError: text });
    }
    store.set({ gitBusy: undefined });
    await this.refreshStatus();
  }

  /** Pulls, and pushes only if the pull worked. */
  async pullThenPush(): Promise<void> {
    if (await this.run("pull")) await this.run("push");
  }
}
