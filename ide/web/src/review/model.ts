import type { BranchSummary, CheckoutParams, CheckRun, ChecksState, FileStat, MergeState, ReviewFile, Session } from "../../../proto/ts/proto.ts";
import { diffPieces } from "../changes/diff.ts";
import { plural, visible } from "../app/text.ts";
import { shortId } from "../gitlog/model.ts";
import { folderKey, sameCheckout } from "../repos/repos.ts";
import { worksIn } from "../trees/running.ts";

type CheckStatus = "not run" | "running" | "passed" | "failed";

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
  return `Will conflict with ${visible(m.into)} in ${files.slice(0, 3).map(visible).join(", ")}${more}`;
}

/** The heading of the regions a merge would conflict in. */
export function regionsTitle(m: MergeState): string {
  const regions = m.regions ?? [];
  const files = new Set(regions.map((r) => r.path)).size;
  return `Where it conflicts: ${plural(regions.length, "region")}${files > 1 ? ` in ${plural(files, "file")}` : ""}`;
}

/** Review's tab, named as the pane and every link to it are. */
export const reviewTitle = (checkout: string) => (checkout ? `Review: ${checkout.replaceAll("\\", "/").split("/").filter(Boolean).pop()}` : "Review");

export interface DiffLine {
  /** The line's number in the new file, or in the old one for a removed line. */
  line: number;
  sign: " " | "+" | "-";
  text: string;
}

export interface DiffFile {
  path: string;
  /** The blobs before and after, "<old id>..<new id>", or "" when git wrote none. */
  blobs: string;
  /** Hunks in order; a null between two of them. */
  lines: (DiffLine | null)[];
}

const escapes: Record<string, number> = { a: 7, b: 8, t: 9, n: 10, v: 11, f: 12, r: 13, '"': 34, "\\": 92 };

/** A path git wrote in C quotes: its octal escapes are UTF-8 bytes. */
function unquote(q: string): string {
  const bytes: number[] = [];
  for (let i = 1; i < q.length - 1; i++) {
    const c = q[i]!;
    if (c !== "\\") {
      bytes.push(...new TextEncoder().encode(c));
      continue;
    }
    const oct = /^[0-7]{3}/.exec(q.slice(i + 1));
    if (oct) {
      bytes.push(parseInt(oct[0], 8));
      i += 3;
    } else {
      const e = q[++i]!;
      bytes.push(escapes[e] ?? e.charCodeAt(0));
    }
  }
  return new TextDecoder().decode(new Uint8Array(bytes));
}

/** The new path in a "diff --git" line. A path with special bytes is quoted. */
function newPath(line: string): string {
  if (line.endsWith('"')) {
    const at = line.lastIndexOf(' "b/');
    if (at >= 0) return unquote('"' + line.slice(at + 4));
  }
  return line.slice(line.lastIndexOf(" b/") + 3);
}

/** A unified diff of a branch, file by file, as one column. */
export function branchFiles(diff: string): DiffFile[] {
  const files: DiffFile[] = [];
  let file: DiffFile | undefined;
  let head = "";
  for (const p of diffPieces(diff)) {
    if (p.kind === "file") {
      if (!p.line.startsWith("diff --git ")) continue;
      // A file that became a link, or the reverse, is written as two parts
      // under one line: it is one file, as the host lists it.
      if (file && p.line === head) continue;
      head = p.line;
      file = { path: newPath(p.line), blobs: "", lines: [] };
      files.push(file);
    } else if (p.kind === "index") {
      if (file) file.blobs = file.blobs ? `${file.blobs} ${p.blobs}` : p.blobs;
    } else if (p.kind === "hunk") {
      if (!file) files.push((file = { path: "", blobs: "", lines: [] }));
      if (file.lines.length > 0) file.lines.push(null);
    } else {
      file!.lines.push({ line: p.kind === "-" ? p.old : p.now, sign: p.kind, text: p.text });
    }
  }
  return files;
}

/**
 * The hunks of each file the host listed: its patch holds those not cut, in
 * the list's order, each named as the list names it. A name read back from
 * the patch can be wrong, as for a folder with " b/" in its name.
 */
export function pairFiles(list: readonly ReviewFile[], patch: readonly DiffFile[]): (DiffFile | undefined)[] {
  let next = 0;
  return list.map((rf) => {
    if (rf.cut || rf.generated) return undefined;
    const f = patch[next++];
    return f && { ...f, path: rf.path };
  });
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

/**
 * How a merge's checks went, for its card and its confirmation alike: each
 * outcome counted, and the commit they ran on when it is not the head.
 */
export function mergeChecksText(s: ChecksState, head: string): string {
  const counts = checkCounts(s);
  if (s.checks.length === 0 || s.runs.length === 0 || s.commit === head) return counts;
  return `${counts}; checks ran on ${shortId(s.commit)}, not the head`;
}

/** What a session's branch holds that the project folder's does not, in a line. */
export function branchLine(s: BranchSummary): string {
  const into = visible(s.into);
  if (s.total > 0) return `${plural(s.total, "commit")} on ${s.branch ? visible(s.branch) : "a detached HEAD"} that ${into} does not have`;
  if (s.branch === s.into) return `This session works in the project folder, on ${into}, so it has no branch of its own`;
  return `${visible(s.branch) || "This detached HEAD"} has no commits that ${into} does not have`;
}

/** "+3 −1", the lines a branch added to a file and removed from it. */
export const fileStatText = (f: FileStat) => (f.binary ? "binary" : `+${f.added} −${f.removed}`);

/** What a review file with no lines to show says in their place: a binary file, or a rename and nothing more. */
export function noLinesText(f: Pick<ReviewFile, "binary" | "from" | "added" | "removed" | "cut" | "generated">): string | undefined {
  if (f.cut || f.generated) return undefined;
  if (f.binary) return f.from ? "Renamed. A binary file, whose contents are not shown." : "A binary file, whose contents are not shown.";
  if (f.from && f.added === 0 && f.removed === 0) return "Renamed, with no other changes.";
  return undefined;
}

/** The merge table: exactly what will be merged, and from where. */
export function mergeFacts(
  m: { commit: string; subject: string; into: string; intoCommit: string; fastForward?: boolean },
  from: string,
  checks: ChecksState | undefined,
): [string, string][] {
  return [
    ["Commit", `${shortId(m.commit)} ${visible(m.subject)}`],
    ["Checks", checks ? mergeChecksText(checks, m.commit) : "Not read"],
    ["Into", `${visible(m.into)} at ${shortId(m.intoCommit)}`],
    [
      "History",
      m.fastForward
        ? `${visible(m.into)} has not moved since the branch started: it can fast-forward to the branch, or take a merge commit`
        : `${visible(m.into)} has moved on since the branch started: a merge commit joins them`,
    ],
    ["Confirming from", from],
  ];
}

/** Whether git changed something a review of this checkout shows. "" is the project's own. */
export function vcsTouches(e: CheckoutParams, at: { projectId: string; checkout: string }, root: string): boolean {
  if (e.projectId !== at.projectId) return false;
  const changed = e.checkout ?? "";
  // The project's own branch is what every worktree merges into.
  if (changed === "" || folderKey(changed) === folderKey(root)) return true;
  return sameCheckout(changed, at.checkout, root);
}

const busy = (state: Session["state"] | undefined) => state === "working" || state === "starting";

/**
 * Follows the sessions' states and says, for each change, whether a session
 * in this checkout may have committed: it was working and has stopped. A
 * session that stays idle or waiting changes often (its tool, a question)
 * and commits nothing, so that is not reported. known is what the list held
 * when following began.
 */
export function stoppedWorking(known: readonly Session[], at: { projectId: string; checkout: string }, root: () => string): (s: Session) => boolean {
  const was = new Map(known.map((s) => [s.id, s.state]));
  return (s) => {
    const before = was.get(s.id);
    was.set(s.id, s.state);
    return busy(before) && !busy(s.state) && s.projectId === at.projectId && sameCheckout(s.checkout, at.checkout, root());
  };
}

/**
 * The session to ask for changes to a worktree's branch: one running in it,
 * a helper before the others, or else the last that worked there.
 */
export function askTarget(sessions: readonly Session[], projectId: string, checkout: string): Session | undefined {
  const here = sessions.filter((s) => s.projectId === projectId && s.checkout !== "" && worksIn(s, checkout));
  const running = here.filter((s) => s.state !== "exited");
  return running.find((s) => s.parentId) ?? running[0] ?? here.at(-1);
}

/** The most conflicting files a resolve prompt names; the rest are counted. */
const promptFiles = 10;

/**
 * What a session is asked to do about a branch that would conflict with into
 * in files. It is typed into the session, so a line break in a name, which
 * would send the prompt early, is written as \n.
 */
export function resolvePrompt(into: string, files: readonly string[]): string {
  const one = (s: string) => s.replace(/[\r\n]/g, (c) => (c === "\n" ? "\\n" : "\\r"));
  const named = files.slice(0, promptFiles).map(one).join(", ");
  const more = files.length > promptFiles ? ` and ${files.length - promptFiles} more` : "";
  into = one(into);
  return `Merging this branch into ${into} would conflict in ${named}${more}. Rebase this branch onto ${into} here in this worktree, resolve each conflict keeping what both sides meant, run the tests, and commit, so the branch merges cleanly.`;
}

/** Why changes cannot be asked of s now, if they cannot. */
export function whyNotAsk(s: { name: string; ended: boolean } | undefined): string | undefined {
  if (!s) return "No session works in this worktree";
  if (s.ended) return `${s.name} has ended. Resume it to ask for changes`;
  return undefined;
}

