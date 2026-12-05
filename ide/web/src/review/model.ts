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

export const reviewTitle = (checkout: string) => (checkout ? `${checkout.replaceAll("\\", "/").split("/").filter(Boolean).pop()} diff` : "Branch diff");

export interface DiffLine {
  /** The line's number in the new file, or in the old one for a removed line. */
  line: number;
  sign: " " | "+" | "-";
  text: string;
}

export interface DiffFile {
  path: string;
  /** Hunks in order; a null between two of them. */
  lines: (DiffLine | null)[];
}

/** A unified diff of a branch, file by file, as one column. */
export function branchFiles(diff: string): DiffFile[] {
  const files: DiffFile[] = [];
  let file: DiffFile | undefined;
  let old = 0;
  let now = 0;
  let inHunk = false;
  for (const line of diff.split("\n")) {
    const head = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (line.startsWith("diff --git ")) {
      inHunk = false;
      file = { path: line.slice(line.lastIndexOf(" b/") + 3), lines: [] };
      files.push(file);
    } else if (head) {
      if (!file) files.push((file = { path: "", lines: [] }));
      if (file.lines.length > 0) file.lines.push(null);
      inHunk = true;
      old = Number(head[1]);
      now = Number(head[2]);
    } else if (!inHunk) {
      continue;
    } else if (line.startsWith("+")) {
      file!.lines.push({ line: now++, sign: "+", text: line.slice(1) });
    } else if (line.startsWith("-")) {
      file!.lines.push({ line: old++, sign: "-", text: line.slice(1) });
    } else if (line.startsWith(" ")) {
      old++;
      file!.lines.push({ line: now++, sign: " ", text: line.slice(1) });
    }
  }
  return files;
}

/** "1 passed, 1 running", as the merge confirmation counts checks. */
export function checkCounts(s: ChecksState): string {
  if (s.checks.length === 0) return "No checks for this project";
  const all = s.checks.map((c) => status(runOf(s, c.name)));
  return (["passed", "running", "failed", "not run"] as const)
    .map((k) => [all.filter((x) => x === k).length, k] as const)
    .filter(([n]) => n > 0)
    .map(([n, k]) => `${n} ${k}`)
    .join(", ");
}

/** The table of x-merge: exactly what will be merged, and from where. */
export function mergeFacts(
  m: { commit: string; subject: string; passed: number; into: string; intoCommit: string },
  from: string,
): [string, string][] {
  return [
    ["Commit", `${m.commit.slice(0, 7)} ${m.subject}`],
    ["Checks", m.passed ? `${m.passed} passed on this commit` : "none for this project"],
    ["Into", `${m.into} at ${m.intoCommit.slice(0, 7)}`],
    ["Confirming from", from],
  ];
}
