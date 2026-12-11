// Git operations that move the checkout: the branch popup's, the git log's and
// the stash's. One that stops for conflicts hands over to the conflict tabs.
import type { OperationResult, Operation, StatusResult } from "../../../proto/ts/proto.ts";
import type { Tab } from "../app/layout.ts";
import { plural } from "../app/text.ts";

/** What an operation needs from the window. */
export interface OperationWindow {
  open(tab: Tab): void;
  say(text: string): void;
  refreshStatus(): Promise<void>;
}

/**
 * Runs an operation and reads the status again, whatever happened. When it
 * stopped for conflicts the first one opens and that is said; otherwise done
 * is said. A failure is thrown to the caller, which shows it where it was asked.
 */
export async function operate(w: OperationWindow, checkout: string, call: () => Promise<OperationResult | object>, done: string): Promise<void> {
  try {
    const res = (await call()) as OperationResult;
    const conflicts = res.conflicts ?? [];
    if (conflicts.length > 0) {
      w.open({ kind: "conflict", path: conflicts[0]!.path, checkout });
      w.say(`Stopped with ${plural(conflicts.length, "conflict")} to resolve.`);
    } else {
      w.say(done);
    }
  } finally {
    await w.refreshStatus();
  }
}

const names: Record<Operation, string> = { merge: "Merge", "cherry-pick": "Cherry-pick", revert: "Revert", rebase: "Rebase", bisect: "Bisect" };

/** The operation under way. A Watch device is told only of a merge. */
export function underWay(s: StatusResult): Operation | undefined {
  return s.operation ?? (s.merging ? "merge" : undefined);
}

/** The card's title and line for the operation under way on branch. */
export function operationText(op: Operation, branch: string): { title: string; text: string } {
  const title = `${names[op]} in progress`;
  if (op === "rebase") return { title, text: "Resolve any conflicts, then continue, or abort to put the branch back as it was." };
  return { title, text: `Resolve any conflicts and commit, or abort to put ${branch} back as it was.` };
}
