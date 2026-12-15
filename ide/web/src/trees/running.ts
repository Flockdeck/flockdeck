// Changing the files of a checkout a session is running in: the change is
// confirmed once, and a second time while a session runs there, read again
// when the first is confirmed so one started meanwhile still counts.
import type { Session, Worktree, WorktreeList } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { folderKey } from "../repos/repos.ts";

/**
 * Whether s works in the folder dir, as the host counts it: started in dir or
 * a folder under it, or in a worktree set that holds dir. "" is the project
 * folder, which only a session started there is in.
 */
export function worksIn(s: Pick<Session, "checkout" | "worktrees">, dir: string): boolean {
  if (s.checkout === dir) return true;
  if (!s.checkout || !dir) return false;
  const at = folderKey(s.checkout);
  const d = folderKey(dir);
  if (at === d || at.startsWith(d + "/")) return true;
  // A session in a worktree set runs in each of its worktrees.
  return !!s.worktrees?.length && d.startsWith(at + "/");
}

/** The sessions of projectId running in checkout. */
export const runningIn = (sessions: Session[], projectId: string, checkout: string) =>
  sessions.filter((s) => s.projectId === projectId && s.state !== "exited" && worksIn(s, checkout));

/**
 * The worktrees Flockdeck made that no session runs in any more: a helper's
 * that was merged, or ended without merging, each left to merge, remove or
 * discard.
 */
export const leftTrees = (list: WorktreeList, sessions: Session[], projectId: string): Worktree[] =>
  list.worktrees.filter((w) => w.made && !w.main && !w.prunable && runningIn(sessions, projectId, w.path).length === 0);

/** "Moves is" or "2 sessions are". */
const whoIs = (running: Session[]) => (running.length === 1 ? `${running[0]!.name} is` : `${running.length} sessions are`);

export interface RunningConfirm {
  projectId: string;
  checkout: string;
  title: string;
  text: string;
  action: string;
  busy: string;
  danger?: boolean;
  /** The second dialog, given who is running: "Moves is". */
  whileRunning: (whoIs: string) => { title: string; text: string; action: string };
  run: () => Promise<void>;
}

export function confirmWhileRunning(app: Controller, c: RunningConfirm) {
  const runningNow = () => runningIn(app.store.get().sessions ?? [], c.projectId, c.checkout);
  const running = runningNow();
  const really = (running: Session[]) =>
    app.store.set({ dialog: { kind: "confirm", ...c.whileRunning(whoIs(running)), busy: c.busy, danger: true, run: c.run } });
  app.store.set({
    dialog: {
      kind: "confirm",
      title: c.title,
      text: c.text + (running.length ? ` ${running.length === 1 ? "A session is" : `${running.length} sessions are`} running in it.` : ""),
      action: running.length ? "Continue..." : c.action,
      busy: c.busy,
      danger: c.danger,
      run: async () => {
        const now = runningNow();
        if (now.length) really(now);
        else await c.run();
      },
    },
  });
}
