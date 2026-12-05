import type { CheckRun, ChecksState } from "../../../proto/ts/proto.ts";

export type CheckStatus = "not run" | "running" | "passed" | "failed";

export function status(run: CheckRun | undefined): CheckStatus {
  if (!run) return "not run";
  if (run.running) return "running";
  return run.exit === 0 ? "passed" : "failed";
}

export const runOf = (s: ChecksState, name: string): CheckRun | undefined => s.runs.find((r) => r.name === name);

/** Why the branch cannot be merged yet, or undefined when every check passed on its commit. */
export function blocked(s: ChecksState): string | undefined {
  if (s.problem) return s.problem;
  if (s.dirty) return "There are uncommitted changes.";
  if (!s.present || s.checks.length === 0) return undefined;
  if (!s.allowed) return "The checks have not been allowed to run.";
  for (const wanted of ["running", "failed", "not run"] as const) {
    const check = s.checks.find((c) => status(runOf(s, c.name)) === wanted);
    if (check) return wanted === "running" ? `${check.name} still running.` : wanted === "failed" ? `${check.name} failed.` : `${check.name} has not run on this commit.`;
  }
  return undefined;
}
