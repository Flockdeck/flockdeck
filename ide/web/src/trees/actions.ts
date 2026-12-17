// What can be done to a worktree from its row: rebase it onto the project
// folder's branch and remove it, each behind the same confirmations on the
// desk and the phone.
import type { Session, Worktree, WorktreeList } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { useBranchList } from "../gitlog/useBranchList.ts";
import { useStore } from "../app/store.ts";
import { plural, visible } from "../app/text.ts";
import { baseOf } from "../files/paths.ts";
import { checkoutName } from "../sessions/model.ts";
import { discardText, ignoredText, treeName } from "./model.ts";
import { confirmWhileRunning, runningIn } from "./running.ts";
import { errorText } from "../app/errors.ts";

/** The project's branch names, for the worktree actions, which are an owner's: none until read. */
export const useBranches = (app: Controller, projectId: string | undefined): string[] => useBranchList(app, projectId, app.watchOnly).value?.branches ?? [];

/**
 * The project's worktrees from the window's forecast, with what can be done to
 * them; no actions until the list is read. The desk's page and the phone's
 * share it.
 */
export function useTrees(app: Controller, projectId: string | undefined, sessions: Session[], fail: (message: string) => void) {
  return useTreesWith(app, projectId, sessions, fail, useBranches(app, projectId));
}

/**
 * useTrees without reading the project's branches, which only rebasing
 * needs: for removing a worktree, as a merge card does.
 */
export function useTreesWith(app: Controller, projectId: string | undefined, sessions: Session[], fail: (message: string) => void, branches: string[] = []) {
  const forecast = useStore(app.forecast.store);
  const list = forecast.projectId === projectId ? forecast.list : undefined;
  const act = list && projectId ? treeActions(app, { projectId, list, branches, sessions, fail }) : undefined;
  return { error: forecast.error, list, act };
}

export interface TreeContext {
  projectId: string;
  list: WorktreeList;
  branches: string[];
  sessions: Session[];
  /** Says why an action could not start. */
  fail: (message: string) => void;
}

export type TreeActions = ReturnType<typeof treeActions>;

export function treeActions(app: Controller, c: TreeContext) {
  const { projectId, list, branches } = c;
  const why = app.whyReadOnly;
  const again = () => app.forecast.load(projectId);
  const here = (w: Worktree, sessions = c.sessions) => runningIn(sessions, projectId, w.path);
  const isBranch = (w: Worktree) => !w.main && !w.prunable;
  /** A worktree by its branch, as the overlap and merge order name it. */
  const nameOf = (path: string) => list.worktrees.find((w) => w.path === path)?.branch ?? path;
  // The branch of the repository's own checkout, which a worktree's branch is rebased onto.
  const projectBranch = (w: Worktree) => list.worktrees.find((x) => x.main && (x.repo ?? "") === (w.repo ?? ""))?.branch ?? "";
  // In a folder of repositories, the branches read are none of theirs; a checkout's branch is one.
  const onto = (w: Worktree) => (w.repo || branches.includes(projectBranch(w)) ? projectBranch(w) : "");
  const rebases = (w: Worktree) => isBranch(w) && !w.merged && !!w.behind && !!onto(w);
  /** The checkout that names a tree: none for the project folder's own. */
  const checkoutOf = (w: Worktree) => (w.main && !w.repo ? "" : w.path);
  /** What a request about a tree says of its repository. */
  const repoOf = (w: Worktree) => (w.repo ? { repo: w.repo } : {});
  const rebaseBlocked = (w: Worktree) => why ?? (w.dirty ? "Commit or stash its changes first" : undefined);
  const removeBlocked = (w: Worktree) => why ?? (w.kept ? `Kept: ${w.kept}` : undefined);
  /**
   * Whether w holds work a removal would keep it for, which Discard throws
   * away instead. Only a tree Flockdeck made: one made by hand may be on a
   * branch that lives on.
   */
  const discards = (w: Worktree) => isBranch(w) && !!w.made && (w.kept === "not merged" || w.kept === "uncommitted work");
  // Why w, read again, would not be discarded now; a session running in it ends first.
  const notDiscarded = (w: Worktree) =>
    discards(w) || (w.made && w.kept === "a session is running in it")
      ? undefined
      : `${treeName(w)} ${w.kept ? `is kept: ${w.kept}` : "has no work left to discard; remove it instead"}.`;

  /** w as the host lists it now: a merge or a commit since the list was read changes what keeps it. */
  const fresh = (w: Worktree): Promise<Worktree> =>
    app.transport.call("vcs.worktrees.list", { projectId, ...repoOf(w) }).then(
      (l) => l.worktrees.find((x) => x.path === w.path) ?? w,
      () => w,
    );

  // Its tabs close with it, and unsaved text in them would go too.
  const unsavedIn = (trees: Worktree[]) => {
    const unsaved = app.buffers.dirty().filter((b) => b.ref.projectId === projectId && trees.some((w) => b.ref.checkout === w.path));
    return unsaved.length > 0 ? `Save or close ${unsaved.map((b) => `${visible(baseOf(b.ref.path))} in ${checkoutName({ checkout: b.ref.checkout })}`).join(", ")} first.` : undefined;
  };
  // Removing deletes its ignored files too, which git cannot bring back.
  const ignoredIn = (w: Worktree) =>
    app.transport.call("vcs.worktrees.ignored", { projectId, ...repoOf(w), path: w.path }).then(
      (i) => ignoredText(i),
      () => "Its ignored files, which git does not keep, could not be counted.",
    );
  // The folders may be gone though a branch was kept: their tabs close
  // whenever a tree is no longer listed.
  const closeRemoved = async (trees: Worktree[]) => {
    const repos = [...new Set(trees.map((w) => w.repo ?? ""))];
    const now = await Promise.all(repos.map((repo) => app.transport.call("vcs.worktrees.list", { projectId, ...(repo ? { repo } : {}) }).catch(() => undefined)));
    for (const w of trees) {
      const listed = now[repos.indexOf(w.repo ?? "")];
      if (listed && !listed.worktrees.some((x) => x.path === w.path)) app.checkoutRemoved(w.path, projectId);
    }
    await again();
  };

  const removeIt = (w: Worktree, deleteBranch: boolean) => async () => {
    try {
      await app.transport.call("vcs.worktrees.remove", { projectId, ...repoOf(w), path: w.path, ...(deleteBranch ? { deleteBranch } : {}) });
      // The row goes without a word otherwise, as a screen reader hears it.
      app.say(`Removed ${treeName(w)}${deleteBranch ? ` and its branch ${visible(w.branch)}` : ""}.`);
    } finally {
      await closeRemoved([w]);
    }
  };

  /**
   * Removes a worktree whose branch was just merged, with the branch, when
   * the merge's confirmation asked to. What keeps it is said instead.
   */
  const removeAfterMerge = async (listed: Worktree) => {
    const w = await fresh(listed);
    const kept = removeBlocked(w) ?? unsavedIn([w]);
    if (kept) return c.fail(`${treeName(w)} was not removed. ${kept}`);
    await removeIt(w, w.branch !== "")();
  };

  const remove = async (listed: Worktree) => {
    const unsaved = unsavedIn([listed]);
    if (unsaved) return c.fail(unsaved);
    const w = await fresh(listed);
    // Its work may have changed since the list was read.
    if (w.kept) return c.fail(`${treeName(w)} is kept: ${w.kept}.`);
    const ignored = await ignoredIn(w);
    // A merged branch is done with: it goes with its folder unless kept.
    const withBranch = !!w.merged && w.branch !== "";
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${treeName(w)}?`,
        text: withBranch
          ? `Deletes the folder ${visible(w.path)} and branch ${visible(w.branch)}, which is merged, so its commits stay.${ignored ? ` ${ignored}` : ""}`
          : `Deletes the folder ${visible(w.path)}.${ignored ? ` ${ignored}` : ""}`,
        action: withBranch ? "Remove with branch" : "Remove",
        busy: "Removing...",
        danger: true,
        run: removeIt(w, withBranch),
        ...(withBranch ? { other: { action: "Remove, keep branch", run: removeIt(w, false) } } : {}),
      },
    });
  };

  /**
   * Throws away a session's work: ends the sessions running in w, then
   * deletes its folder and its branch, merged or not, after one confirmation
   * that says what goes.
   */
  const discard = async (listed: Worktree) => {
    const unsaved = unsavedIn([listed]);
    if (unsaved) return c.fail(unsaved);
    const w = await fresh(listed);
    const not = notDiscarded(w);
    if (not) return c.fail(not);
    const ignored = await ignoredIn(w);
    const running = here(w, app.state.sessions ?? []);
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Discard the work in ${treeName(w)}?`,
        text: discardText(w, projectBranch(w), running.map((s) => s.name), ignored),
        action: "Discard work",
        busy: "Discarding...",
        danger: true,
        run: async () => {
          // Read again, so no session is ended for a discard the host would refuse.
          const not = notDiscarded(await fresh(w));
          if (not) throw new Error(not);
          // Those started since the dialog opened end too.
          for (const s of here(w, app.state.sessions ?? [])) await app.transport.call("sessions.end", { id: s.id });
          try {
            await app.transport.call("vcs.worktrees.remove", { projectId, ...repoOf(w), path: w.path, discard: true });
            app.say(`Discarded ${treeName(w)}${w.branch ? ` and its branch ${visible(w.branch)}` : ""}.`);
          } finally {
            await closeRemoved([w]);
          }
        },
      },
    });
  };

  /**
   * How a row offers to take w away: Remove for one done with, or Discard
   * work for one whose work would keep it, as on every row and merge card.
   */
  const removal = (w: Worktree): { label: string; blocked: string | undefined; run: () => void } =>
    discards(w)
      ? { label: "Discard work...", blocked: why, run: () => void discard(w) }
      : { label: "Remove...", blocked: removeBlocked(w), run: () => void remove(w) };

  // A session running in the tree has its files moved under it, so that
  // takes a second confirmation.
  const rebase = (w: Worktree) => {
    const name = treeName(w);
    const to = onto(w);
    confirmWhileRunning(app, {
      projectId,
      checkout: w.path,
      title: `Rebase ${name} onto ${visible(to)}?`,
      text: `Replays the ${plural(w.ahead ?? 0, "commit")} of ${visible(w.branch)} on top of ${visible(to)}, which is ${plural(w.behind ?? 0, "commit")} ahead of it. If they conflict, the rebase stops in the worktree: resolve them in its Changes, then continue the rebase there.`,
      action: "Rebase",
      busy: "Rebasing...",
      whileRunning: (who) => ({
        title: `Rebase ${name} while ${who} running?`,
        text: "The files in the worktree change under the running session, and an edit it is making may land on the new base or be refused. Pausing the session first is safer.",
        action: "Rebase anyway",
      }),
      run: async () => {
        const r = await app.transport.call("vcs.integrate", { projectId, checkout: w.path, branch: to, rebase: true });
        await again();
        const first = r.conflicts?.[0];
        if (!first) return app.say(`Rebased ${name} onto ${visible(to)}.`);
        // As a merge that conflicts does: the worktree's Changes, and its first conflict open.
        app.setCheckout(w.path);
        app.showTool("changes", false);
        app.open({ kind: "conflict", path: first.path, checkout: w.path });
        app.say(`The rebase of ${name} stopped on ${plural(r.conflicts!.length, "conflict")}. Resolve them in its Changes, then continue the rebase there.`);
      },
    });
  };

  // Entries whose folders are gone, which git keeps until pruned.
  const stale = list.worktrees.filter((w) => w.prunable);
  const prune = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Prune ${stale.length} stale ${stale.length === 1 ? "entry" : "entries"}?`,
        text: `Drops git's record of these missing folders: ${stale.map((w) => visible(w.path)).join(", ")}`,
        action: "Prune",
        busy: "Pruning...",
        run: async () => {
          // Each repository with a stale entry keeps its own record.
          const repos = [...new Set(stale.map((w) => w.repo ?? ""))];
          await Promise.all(repos.map((repo) => app.transport.call("vcs.worktrees.prune", { projectId, ...(repo ? { repo } : {}) })));
          await again();
          app.say(`Pruned ${stale.length} stale ${stale.length === 1 ? "entry" : "entries"}.`);
        },
      },
    });

  // Worktrees whose branches are merged and that nothing keeps: their work
  // is in the project's branch, so the folders and branches are done with.
  const merged = list.worktrees.filter((w) => isBranch(w) && w.merged && !w.kept);
  const removeMerged = async () => {
    const trees = merged;
    const unsaved = unsavedIn(trees);
    if (unsaved) return c.fail(unsaved);
    const ignored = (await Promise.all(trees.map(ignoredIn))).map((text, i) => text && `${treeName(trees[i]!)}: ${text}`).filter(Boolean);
    const n = plural(trees.length, "merged worktree");
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${n}?`,
        text: `Deletes the folders and their branches, which are merged, so their commits stay: ${trees.map((w) => `${treeName(w)} (${visible(w.branch)})`).join(", ")}.${ignored.length ? ` ${ignored.join(" ")}` : ""}`,
        action: "Remove all",
        busy: "Removing...",
        danger: true,
        run: async () => {
          const kept: string[] = [];
          // One at a time: each repository's git takes one change at a time.
          for (const w of trees) {
            await app.transport.call("vcs.worktrees.remove", { projectId, ...repoOf(w), path: w.path, deleteBranch: true }).catch((e: unknown) => {
              kept.push(`${treeName(w)}: ${errorText(e, app.machine)}`);
            });
          }
          await closeRemoved(trees);
          const gone = trees.length - kept.length;
          app.say(`Removed ${plural(gone, "merged worktree")} and ${gone === 1 ? "its branch" : "their branches"}.${kept.length ? ` Not removed: ${kept.join("; ")}.` : ""}`);
        },
      },
    });
  };

  return { projectId, list, branches, stale, prune, merged, removeMerged, nameOf, here, isBranch, projectBranch, onto, checkoutOf, rebases, rebaseBlocked, removeBlocked, rebase, remove, removeAfterMerge, discards, discard, removal };
}
