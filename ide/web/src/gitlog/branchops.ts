// What can be done with a branch picked in the Branches popup, and with a
// commit in the git log. Each runs on the checkout open in Changes.
import type { RefList } from "../../../proto/ts/proto.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";
import { HostError, type Transport } from "../net/transport.ts";
import { operate, type OperationWindow } from "./ops.ts";
import { shortId } from "./model.ts";
import { plural, visible } from "../app/text.ts";

/** A branch picked in the popup. */
export interface Picked {
  name: string;
  remote: boolean;
  /** A tag rather than a branch. */
  tag?: boolean;
}

/** What the branch actions need from the window. */
export interface BranchWindow extends OperationWindow {
  readonly transport: Pick<Transport, "call">;
  readonly store: Store<Pick<State, "dialog">>;
}

export interface BranchAction {
  label: string;
  run: () => Promise<void>;
  danger?: boolean;
  /** It only reads, so a Watch device has it too. */
  read?: boolean;
}

type Base = { projectId: string; checkout: string };

/** Whether git refused a checkout because it would write over uncommitted changes. */
export const blockedByChanges = (e: unknown): boolean =>
  e instanceof HostError && /would be overwritten by (checkout|switch)|Please commit your changes or stash them/.test(`${e.message}\n${e.detail ?? ""}`);

/**
 * Checks out branch. With uncommitted changes it asks first whether they
 * come along or are stashed, since git carries them across without a word.
 * When git refuses because they would be written over, offers to stash them
 * first and check out then; the stash is in Stashes, to apply on either branch.
 */
async function checkOut(w: BranchWindow, base: Base, branch: string, remote: boolean): Promise<void> {
  const changed = (await w.transport.call("vcs.status", base).catch(() => undefined))?.changes.length ?? 0;
  if (changed === 0) return switchTo(w, base, branch, remote, "");
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Check out ${visible(branch)} with your uncommitted changes?`,
      text: `${plural(changed, "file has", "files have")} uncommitted changes. Bring them to ${visible(branch)}, where they stay uncommitted, or stash them and check it out clean: Stashes keeps them, to apply on either branch later.`,
      action: "Bring them",
      busy: "Checking out...",
      run: () => switchTo(w, base, branch, remote, " Your uncommitted changes came with it."),
      other: { action: "Stash and check out", run: () => stashThenSwitch(w, base, branch, remote) },
    },
  });
}

const stashThenSwitch = async (w: BranchWindow, base: Base, branch: string, remote: boolean) => {
  await w.transport.call("vcs.stash", { ...base, message: `Before checking out ${branch}` });
  await operate(w, base.checkout, () => w.transport.call("vcs.switch", { ...base, branch, ...(remote && { remote: true }) }), `Checked out ${visible(branch)}. Your changes are in Stashes.`);
};

/** Checks out branch, and offers the stash when git refuses over uncommitted changes. */
async function switchTo(w: BranchWindow, base: Base, branch: string, remote: boolean, carried: string): Promise<void> {
  const done = `Checked out ${visible(branch)}.${carried}`;
  const go = () => operate(w, base.checkout, () => w.transport.call("vcs.switch", { ...base, branch, ...(remote && { remote: true }) }), done);
  try {
    await go();
  } catch (e) {
    if (!blockedByChanges(e)) throw e;
    w.store.set({
      dialog: {
        kind: "confirm",
        title: `Stash your changes and check out ${visible(branch)}?`,
        text: "Your uncommitted changes touch files that differ on that branch, so git will not check it out over them. Stashing keeps them in Stashes, to apply on either branch later.",
        action: "Stash and check out",
        busy: "Stashing...",
        run: () => stashThenSwitch(w, base, branch, remote),
      },
    });
  }
}

/** Asks for the name of a new branch at from, and checks it out. */
export function newBranch(w: BranchWindow, base: Base, from: string, fromLabel: string): void {
  w.store.set({
    dialog: {
      kind: "rename",
      title: `New branch from ${visible(fromLabel)}`,
      value: "",
      label: "Branch name",
      action: "Create",
      run: (name) =>
        operate(w, base.checkout, () => w.transport.call("vcs.branchCreate", { ...base, name, from, switch: true }), `Checked out the new branch ${visible(name)}.`),
    },
  });
}

/**
 * Deletes a branch with no question, since Undo puts it back where it was,
 * and asks first only when git finds it not merged, to force it.
 */
export function deleteBranch(w: BranchWindow, base: Base, name: string): Promise<void> {
  const del = (force: boolean) => async () => {
    try {
      const gone = await w.transport.call("vcs.branchDelete", { ...base, name, force });
      // Its commits are kept by git for a while, found again by the commit it was at.
      const undo = () =>
        void w.transport
          .call("vcs.branchCreate", { ...base, name, from: gone.commit })
          .then(() => w.say(`${visible(name)} is back at ${gone.short}.`), (e: unknown) => w.say(`${visible(name)} could not be put back: ${e instanceof Error ? e.message : String(e)}`));
      w.say(`Deleted ${visible(name)} at ${gone.short}. git branch ${visible(name)} ${gone.short} restores it.`, { label: "Undo", run: undo });
    } catch (e) {
      if (force || !(e instanceof HostError) || e.code !== "conflict") throw e;
      w.store.set({
        dialog: {
          kind: "confirm",
          title: `Delete ${visible(name)} anyway?`,
          text: `${visible(name)} has commits that are not merged, which no branch will hold once it is deleted. Undo, offered once it is gone, puts the branch back where it was.`,
          action: "Delete anyway",
          busy: "Deleting...",
          danger: true,
          run: del(true),
        },
      });
    }
  };
  return del(false)();
}

/** The actions for a branch picked in the popup. close closes the popup. */
export function branchActions(w: BranchWindow, base: Base, refs: RefList, b: Picked, close: () => void): BranchAction[] {
  const current = refs.current;
  const call = w.transport.call.bind(w.transport);
  const andClose = (run: () => Promise<void>) => async () => {
    await run();
    close();
  };
  const fromHere: BranchAction = { label: "New branch from here...", run: async () => newBranch(w, base, b.remote ? b.name : `refs/heads/${b.name}`, b.name) };
  // The current branch's commits beside this one's, in a tab.
  const compare: BranchAction[] =
    current && b.name !== current
      ? [{ label: `Compare with ${visible(current)}`, read: true, run: async () => (w.open({ kind: "compareBranches", checkout: base.checkout, a: current, b: b.name }), close()) }]
      : [];
  if (b.remote) {
    return [
      { label: "Check out", run: andClose(() => checkOut(w, base, b.name, true)) },
      fromHere,
      ...compare,
    ];
  }
  const local = refs.local.find((x) => x.name === b.name);
  const rename: BranchAction = {
    label: "Rename...",
    run: async () =>
      w.store.set({
        dialog: {
          kind: "rename",
          title: `Rename ${visible(b.name)}`,
          value: b.name,
          run: async (to) => {
            await call("vcs.branchRename", { ...base, name: b.name, to });
            w.say(`Renamed ${visible(b.name)} to ${visible(to)}.`);
          },
        },
      }),
  };
  if (b.name === current) return [fromHere, rename];
  const actions: BranchAction[] = [];
  if (!local?.worktree) actions.push({ label: "Check out", run: andClose(() => checkOut(w, base, b.name, false)) });
  actions.push(fromHere, ...compare);
  if (current) {
    actions.push(
      { label: `Merge into ${visible(current)}`, run: andClose(() => operate(w, base.checkout, () => call("vcs.integrate", { ...base, branch: b.name }), `Merged ${visible(b.name)} into ${visible(current)}.`)) },
      { label: `Rebase ${visible(current)} onto ${visible(b.name)}`, run: andClose(() => operate(w, base.checkout, () => call("vcs.integrate", { ...base, branch: b.name, rebase: true }), `Rebased ${visible(current)} onto ${visible(b.name)}.`)) },
    );
  }
  actions.push(rename);
  if (!local?.worktree) actions.push({ label: "Delete", danger: true, run: () => deleteBranch(w, base, b.name) });
  return actions;
}

const commitsName = (commits: string[]) => (commits.length === 1 ? shortId(commits[0]!) : plural(commits.length, "commit"));

/** Applies commits of the log to the checkout's branch, the oldest first. */
export function cherryPick(w: BranchWindow, base: Base, commits: string[]): Promise<void> {
  return operate(w, base.checkout, () => w.transport.call("vcs.cherryPick", { ...base, commits }), `Cherry-picked ${commitsName(commits)}.`);
}

/** Adds a commit for each of commits that undoes it, the newest first. */
export function revertCommit(w: BranchWindow, base: Base, commits: string[]): Promise<void> {
  return operate(w, base.checkout, () => w.transport.call("vcs.revertCommit", { ...base, commits }), `Reverted ${commitsName(commits)}.`);
}

/**
 * Asks, then takes the last commit off the branch, keeping its changes staged
 * in the files, as a soft reset to its parent does. back is given its message,
 * to commit again with. A merge or the first commit is refused: there is no
 * one commit to go back to.
 */
export async function undoLastCommit(w: BranchWindow, base: Base, back: (message: string) => void): Promise<void> {
  const last = await w.transport.call("vcs.lastCommit", base);
  if (last.parents.length !== 1) {
    throw new Error(last.parents.length === 0 ? "The last commit is the first one, so there is nothing to go back to." : "The last commit is a merge. Reset the branch from the git log instead.");
  }
  const pushed = last.pushed.length > 0 ? ` It is already on ${last.pushed.map(visible).join(", ")}, so a plain push is then refused there; Push... offers to replace it with force with lease.` : "";
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Undo "${visible(last.subject)}"?`,
      text: `The branch goes back one commit. Its changes stay in your files, staged, and its message goes back in the box.${pushed}`,
      action: "Undo commit",
      busy: "Undoing...",
      danger: last.pushed.length > 0,
      run: async () => {
        await operate(w, base.checkout, () => w.transport.call("vcs.reset", { ...base, commit: last.parents[0]!, mode: "soft", expectedHead: last.id }), `Undid the commit "${visible(last.subject)}".`);
        back(last.message);
      },
    },
  });
}

/** Asks how to reset the branch to commit, saying what goes, while HEAD is still head. */
export function resetTo(w: BranchWindow, base: Base, commit: string, head: string): void {
  w.store.set({ dialog: { kind: "reset", checkout: base.checkout, commit, head } });
}
