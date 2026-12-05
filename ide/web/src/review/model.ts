import type { CheckRun, ChecksState } from "../../../proto/ts/proto.ts";

export type CheckStatus = "not run" | "running" | "passed" | "failed";

export function status(run: CheckRun | undefined): CheckStatus {
  if (!run) return "not run";
  if (run.running) return "running";
  return run.exit === 0 ? "passed" : "failed";
}

export const runOf = (s: ChecksState, name: string): CheckRun | undefined => s.runs.find((r) => r.name === name);
