// What can be done to a worktree from its row: rebase it onto the project
// folder's branch and remove it, each behind the same confirmations on the
// desk and the phone.
import type { Session, Worktree, WorktreeList } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { useBranchList } from "../gitlog/useBranchList.ts";
import { useStore } from "../app/store.ts";
import { plural, visible } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";
import { checkoutName } from "../sessions/model.ts";
import { ignoredText } from "./model.ts";
import { confirmWhileRunning, runningIn } from "./running.ts";

/** The project's branch names, for the worktree actions, which are an owner's: none until read. */
export const useBranches = (app: Controller, projectId: string | undefined): string[] => useBranchList(app, projectId, app.watchOnly).value?.branches ?? [];

/**
 * The project's worktrees from the window's forecast, with what can be done to
 * them; no actions until the list is read. The desk's page and the phone's
 * share it.
 */
export function useTrees(app: Controller, projectId: string | undefined, sessions: Session[], fail: (message: string) => void) {
  const forecast = useStore(app.forecast.store);
  const branches = useBranches(app, projectId);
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
  // The project folder's branch, which a worktree's branch is rebased onto.
  const projectBranch = list.worktrees.find((w) => w.main)?.branch ?? "";
  const onto = branches.includes(projectBranch) ? projectBranch : "";
  const rebases = (w: Worktree) => isBranch(w) && !w.merged && !!w.behind && !!onto;
  const rebaseBlocked = (w: Worktree) => why ?? (w.dirty ? "Commit or stash its changes first" : undefined);
  const removeBlocked = (w: Worktree) => why ?? (w.kept ? `Kept: ${w.kept}` : undefined);

  const remove = async (w: Worktree) => {
    // Its tabs close with it, and unsaved text in them would go too.
    const unsaved = app.buffers.dirty().filter((b) => b.ref.projectId === projectId && b.ref.checkout === w.path);
    if (unsaved.length > 0) return c.fail(`Save or close ${unsaved.map((b) => visible(baseOf(b.ref.path))).join(", ")} in ${checkoutName({ checkout: w.path })} first.`);
    // Removing deletes its ignored files too, which git cannot bring back.
    const ignored = await app.transport.call("vcs.worktrees.ignored", { projectId, path: w.path }).then(
      (i) => ignoredText(i),
      () => "Its ignored files, which git does not keep, could not be counted.",
    );
    // A merged branch is done with: it goes with its folder unless kept.
    const withBranch = branches.includes(w.branch);
    const removeIt = (deleteBranch: boolean) => async () => {
      try {
        await app.transport.call("vcs.worktrees.remove", { projectId, path: w.path, ...(deleteBranch ? { deleteBranch } : {}) });
        // The row goes without a word otherwise, as a screen reader hears it.
        app.say(`Removed ${checkoutName({ checkout: w.path })}${deleteBranch ? ` and its branch ${visible(w.branch)}` : ""}.`);
      } finally {
        // The folder may be gone though the branch was kept: its tabs close
        // whenever the tree is no longer listed.
        const now = await app.transport.call("vcs.worktrees.list", { projectId }).catch(() => undefined);
        if (now && !now.worktrees.some((x) => x.path === w.path)) app.checkoutRemoved(w.path, projectId);
        await again();
      }
    };
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${checkoutName({ checkout: w.path })}?`,
        text: withBranch
          ? `Deletes the folder ${visible(w.path)} and branch ${visible(w.branch)}, which is merged, so its commits stay.${ignored ? ` ${ignored}` : ""}`
          : `Deletes the folder ${visible(w.path)}.${ignored ? ` ${ignored}` : ""}`,
        action: withBranch ? "Remove with branch" : "Remove",
        busy: "Removing...",
        danger: true,
        run: removeIt(withBranch),
        ...(withBranch ? { other: { action: "Remove, keep branch", run: removeIt(false) } } : {}),
      },
    });
  };

  // A session running in the tree has its files moved under it, so that
  // takes a second confirmation.
  const rebase = (w: Worktree) => {
    const name = checkoutName({ checkout: w.path });
    confirmWhileRunning(app, {
      projectId,
      checkout: w.path,
      title: `Rebase ${name} onto ${visible(onto)}?`,
      text: `Replays the ${plural(w.ahead ?? 0, "commit")} of ${visible(w.branch)} on top of ${visible(onto)}, which is ${plural(w.behind ?? 0, "commit")} ahead of it. If they conflict, the rebase stops for you to resolve them.`,
      action: "Rebase",
      busy: "Rebasing...",
      whileRunning: (who) => ({
        title: `Rebase ${name} while ${who} running?`,
        text: "The files in the worktree change under the running session, and an edit it is making may land on the new base or be refused. Pausing the session first is safer.",
        action: "Rebase anyway",
      }),
      run: async () => {
        const r = await app.transport.call("vcs.integrate", { projectId, checkout: w.path, branch: onto, rebase: true });
        await again();
        app.say(r.conflicts?.length ? `The rebase of ${name} stopped on conflicts: resolve them in its Changes.` : `Rebased ${name} onto ${visible(onto)}.`);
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
          await app.transport.call("vcs.worktrees.prune", { projectId });
          await again();
          app.say(`Pruned ${stale.length} stale ${stale.length === 1 ? "entry" : "entries"}.`);
        },
      },
    });

  return { projectId, list, branches, stale, prune, nameOf, here, isBranch, projectBranch, onto, rebases, rebaseBlocked, removeBlocked, rebase, remove };
}
