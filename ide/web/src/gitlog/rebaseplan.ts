// The plan of an interactive rebase as the dialog edits it: every commit after
// the one it starts from, oldest first, each with what to do with it.
import type { CommitInfo, RebaseAction, RebaseStep } from "../../../proto/ts/proto.ts";

export interface PlannedStep {
  commit: CommitInfo;
  action: RebaseAction;
  /** The new message of a reword. */
  message: string;
}

/**
 * The commits after onto, newest first, from the log's first page, when they
 * are a straight line of ordinary commits from HEAD down to it; undefined
 * when there are none or the line forks.
 */
export function rebaseRange(commits: CommitInfo[], onto: string): CommitInfo[] | undefined {
  const at = commits.findIndex((c) => c.id === onto);
  if (at < 1) return undefined;
  const range = commits.slice(0, at);
  return range.every((c, i) => c.parents.length === 1 && c.parents[0] === commits[i + 1]!.id) ? range : undefined;
}

/** Every commit picked, oldest first, from commits as the log lists them, newest first. */
export const planOf = (commits: CommitInfo[]): PlannedStep[] => [...commits].reverse().map((commit) => ({ commit, action: "pick", message: commit.subject }));

/** The plan with step i moved one place earlier (by -1) or later (by 1). */
export function moved(plan: PlannedStep[], i: number, by: -1 | 1): PlannedStep[] {
  const j = i + by;
  if (j < 0 || j >= plan.length) return plan;
  const next = [...plan];
  [next[i], next[j]] = [next[j]!, next[i]!];
  return next;
}

/** Why the plan cannot run, or undefined when it can. order is the commits' ids as they are now, oldest first. */
export function planProblem(plan: PlannedStep[], order: string[]): string | undefined {
  const first = plan.find((s) => s.action !== "drop");
  if (first && (first.action === "squash" || first.action === "fixup")) return "The first commit kept cannot be squashed or fixed up: there is none before it to go into";
  if (plan.some((s) => s.action === "reword" && !s.message.trim())) return "A reworded commit needs a message";
  if (plan.every((s, i) => s.action === "pick" && s.commit.id === order[i])) return "Nothing would change";
  return undefined;
}

/** The plan as vcs.rebase takes it. */
export const stepsOf = (plan: PlannedStep[]): RebaseStep[] =>
  plan.map((s) => (s.action === "reword" ? { commit: s.commit.id, action: s.action, message: s.message } : { commit: s.commit.id, action: s.action }));

export const actionLabels: Record<RebaseAction, string> = {
  pick: "Pick",
  reword: "Reword",
  squash: "Squash into the one above",
  fixup: "Fix up into the one above",
  drop: "Drop",
};
