// Git operations that move the checkout: the branch popup's, the git log's and
// the stash's. One that stops for conflicts hands over to the conflict tabs.
import type { OperationProgress, OperationResult, Operation, StatusResult } from "../../../proto/ts/proto.ts";
import type { Tab } from "../app/layout.ts";
import { plural, visible } from "../app/text.ts";
import { shortId } from "./model.ts";

/** What an operation needs from the window. */
export interface OperationWindow {
  open(tab: Tab): void;
  say(text: string, action?: { label: string; run: () => void }): void;
  refreshStatus(): Promise<void>;
}

/**
 * Runs an operation and reads the status again, whatever happened. When it
 * stopped for conflicts the first one opens and that is said; otherwise done
 * is said, with undo when it can be taken back. A failure is thrown to the
 * caller, which shows it where it was asked.
 */
export async function operate(w: OperationWindow, checkout: string, call: () => Promise<OperationResult | object>, done: string, undo?: { label: string; run: () => void }): Promise<void> {
  try {
    const res = (await call()) as OperationResult;
    const conflicts = res.conflicts ?? [];
    if (conflicts.length > 0) {
      w.open({ kind: "conflict", path: conflicts[0]!.path, checkout });
      w.say(`Stopped with ${plural(conflicts.length, "conflict")} to resolve.`);
    } else {
      w.say(done, undo);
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
  if (op === "merge") return { title, text: `Resolve any conflicts and commit, or abort to put ${branch} back as it was.` };
  return { title, text: `Resolve any conflicts, then continue, or abort to put ${branch} back as it was.` };
}

/** Where an operation that works through commits stopped, in words. */
export function progressText(p: OperationProgress | undefined): string {
  if (!p) return "";
  const at = p.commit ? `Stopped at ${shortId(p.commit)}${p.subject ? ` ${visible(p.subject)}` : ""}` : "Stopped";
  if (p.total) return `${at}, commit ${p.step} of ${p.total}.`;
  return p.left > 0 ? `${at}, with ${plural(p.left, "more commit")} to apply.` : `${at}.`;
}

/** The operations that go on with Continue and can skip the commit they stopped at. */
export const goesOn = (op: Operation) => op === "rebase" || op === "cherry-pick" || op === "revert";
