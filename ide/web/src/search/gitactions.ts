// What git does from Search: the Changes tool window's actions, found by name
// as its buttons say them. One the window cannot do now is listed with why.
import type { Controller } from "../app/controller.ts";
import { underWay } from "../gitlog/ops.ts";
import { refocus } from "../controls/opener.ts";
import { errorText } from "../app/errors.ts";

export interface GitAction {
  label: string;
  run: () => void;
  /** Why it cannot run now. */
  off?: string | undefined;
  detail?: string;
}

/** The git actions on the checkout git works on; none outside a repository. */
export function gitActions(app: Controller, commitKey: string): GitAction[] {
  const { projectId, status } = app.state;
  if (!projectId || typeof status !== "object") return [];
  const checkout = app.gitCheckout();
  const base = { projectId, checkout };
  const owner = app.whyReadOnly;
  const op = underWay(status) ? "Finish or abort the operation in progress first" : undefined;
  const changes = () => (app.setCheckout(checkout), app.showTool("changes", false));
  // Commit is pressed in Changes, with the message written there; what it takes is shown there.
  return [
    {
      label: "Commit...",
      detail: `${commitKey} in the message field`,
      off: owner ?? (status.changes.length === 0 && !op ? "No changes to commit" : undefined),
      run: () => (changes(), refocus(".commit textarea")),
    },
    { label: "Push...", off: owner, run: () => app.store.set({ dialog: { kind: "push" } }) },
    { label: "Pull", off: owner ?? op, run: () => void app.git("pull") },
    { label: "Fetch", off: owner, run: () => void app.git("fetch") },
    {
      label: "Stash changes...",
      off: owner ?? op ?? (status.changes.length === 0 ? "No changes to stash" : undefined),
      run: () => void import("../changes/Changes.tsx").then((m) => m.stash(app, base)),
    },
    {
      label: "Undo last commit...",
      off: owner ?? op ?? (!status.head ? "Nothing is committed yet" : undefined),
      run: () =>
        void import("../gitlog/branchops.ts").then((m) =>
          m.undoLastCommit(app, base, (commitMessage) => app.store.set({ commitMessage })).catch((e: unknown) => app.say(errorText(e, app.machine))),
        ),
    },
    { label: "Branches...", run: () => app.store.set({ dialog: { kind: "branches" } }) },
    { label: "Git log", run: () => app.open({ kind: "gitLog", checkout }) },
    { label: "Stashes", run: () => app.open({ kind: "stashes", checkout }) },
    { label: "Review changes", run: () => app.showReview(checkout) },
  ];
}
