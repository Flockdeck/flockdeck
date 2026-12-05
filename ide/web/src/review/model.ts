import type { CheckRun, ChecksState, MergeState } from "../../../proto/ts/proto.ts";

export type CheckStatus = "not run" | "running" | "passed" | "failed";

export function status(run: CheckRun | undefined): CheckStatus {
  if (!run) return "not run";
  if (run.running) return "running";
  return run.exit === 0 ? "passed" : "failed";
}

export const runOf = (s: ChecksState, name: string): CheckRun | undefined => s.runs.find((r) => r.name === name);

/** The project's own checkout, which has no branch of its own to merge. */
export const selfMerge = (m: MergeState) => m.branch !== "" && m.branch === m.into;

export function conflictWarning(m: MergeState): string | undefined {
  const files = m.conflicts ?? [];
  if (files.length === 0) return undefined;
  const more = files.length > 3 ? ` and ${files.length - 3} more` : "";
  return `Will conflict with ${m.into} in ${files.slice(0, 3).join(", ")}${more}`;
}

export const reviewTitle = (checkout: string) => (checkout ? `Review ${checkout.replaceAll("\\", "/").split("/").filter(Boolean).pop()}` : "Review");
