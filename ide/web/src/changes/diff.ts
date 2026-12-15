// A unified diff as two columns.
import type { Change, DiffLine, HunkAction } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";

export interface Cell {
  line: number;
  text: string;
  changed: boolean;
}

export interface Row {
  left?: Cell;
  right?: Cell;
  /** A hunk heading, drawn across both columns. */
  hunk?: string;
}

type DiffPiece =
  /** A "diff ..." line, which ends the hunks of the file before it. */
  | { kind: "file"; line: string }
  /** A file's "index <old>..<new>" line: the blobs, as ids, without the mode. */
  | { kind: "index"; blobs: string }
  | { kind: "hunk"; line: string; old: number; now: number }
  /** A line of a hunk, with its number in the old and the new file. */
  | { kind: " " | "+" | "-"; text: string; old: number; now: number };

/** A unified diff, line by line. Headings other than "diff", "index" and "@@" are left out. */
export function* diffPieces(diff: string): Generator<DiffPiece> {
  let old = 0;
  let now = 0;
  let inHunk = false;
  for (const line of diff.split("\n")) {
    const head = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (head) {
      inHunk = true;
      old = Number(head[1]);
      now = Number(head[2]);
      yield { kind: "hunk", line, old, now };
    } else if (line.startsWith("diff ")) {
      inHunk = false;
      yield { kind: "file", line };
    } else if (!inHunk && /^index [0-9a-f]+\.\.[0-9a-f]+/.test(line)) {
      yield { kind: "index", blobs: line.slice(6).split(" ")[0]! };
    } else if (inHunk && (line[0] === " " || line[0] === "+" || line[0] === "-")) {
      yield { kind: line[0], text: line.slice(1), old, now };
      if (line[0] !== "+") old++;
      if (line[0] !== "-") now++;
    }
  }
}

export function sideBySide(diff: string): Row[] {
  const rows: Row[] = [];
  let removed: Cell[] = [];
  let added: Cell[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) rows.push({ left: removed[i], right: added[i] });
    removed = [];
    added = [];
  };
  for (const p of diffPieces(diff)) {
    if (p.kind === "-") removed.push({ line: p.old, text: p.text, changed: true });
    else if (p.kind === "+") added.push({ line: p.now, text: p.text, changed: true });
    else {
      flush();
      if (p.kind === "hunk") rows.push({ hunk: p.line });
      else if (p.kind === " ") rows.push({ left: { line: p.old, text: p.text, changed: false }, right: { line: p.now, text: p.text, changed: false } });
    }
  }
  flush();
  return rows;
}

/** A changed line of a diff, as vcs.hunk names it. */
export const diffLine = (sign: "-" | "+", cell: Cell): DiffLine => ({ side: sign === "+" ? "new" : "old", line: cell.line });

/** A changed line as a key of a set of picked lines. */
export const lineKey = (l: DiffLine) => `${l.side}:${l.line}`;

/** The keys of the changed lines of rows, in the order they are drawn: each row's left, then its right. */
export function changedKeys(rows: Row[]): string[] {
  return rows.flatMap((r) =>
    r.hunk !== undefined ? [] : ([["-", r.left], ["+", r.right]] as const).flatMap(([sign, cell]) => (cell?.changed ? [lineKey(diffLine(sign, cell))] : [])),
  );
}

/** picked with every line from from to to, both included, in order, picked too. Only to is picked when from is not in order. */
export function pickRange(order: readonly string[], picked: ReadonlySet<string>, from: string | undefined, to: string): Set<string> {
  const next = new Set(picked);
  const [a, b] = [from === undefined ? -1 : order.indexOf(from), order.indexOf(to)];
  if (a < 0 || b < 0) return next.add(to);
  for (const k of order.slice(Math.min(a, b), Math.max(a, b) + 1)) next.add(k);
  return next;
}

/** The picked lines of each hunk of rows, by the hunk's place in the diff. */
export function pickedByHunk(rows: Row[], picked: ReadonlySet<string>): DiffLine[][] {
  const out: DiffLine[][] = [];
  for (const r of rows) {
    if (r.hunk !== undefined) out.push([]);
    else
      for (const [sign, cell] of [["-", r.left], ["+", r.right]] as const) {
        if (cell?.changed && out.length > 0 && picked.has(lineKey(diffLine(sign, cell)))) out[out.length - 1]!.push(diffLine(sign, cell));
      }
  }
  return out;
}

/** The numbers of the lines on disk that a unified diff added or changed. */
export const changedLines = (diff: string): number[] => sideBySide(diff).flatMap((r) => (r.right?.changed ? [r.right.line] : []));

const untracked = (c: Change) => c.index === "?" || c.worktree === "?";

/** The word shown beside a changed file in the tree. */
export const changeWord = (c: Change) => (c.conflict ? "conflict" : "changed");

/** Whether the index holds something of the change that the last commit does not. */
export const hasStaged = (c: Change) => c.index !== "" && c.index !== " " && c.index !== "." && c.index !== "?";

/** Whether the change has something staged that Unstage would take out of the
 * index, leaving the file as it is. Where Revert already only unstages (a file
 * not in the last commit), it is not offered twice. */
export function canUnstage(c: Change): boolean {
  return hasStaged(c) && !c.conflict && revertText(c).action === "Revert";
}

/** The two diffs of a change: what is not staged yet, and what is. */
export type DiffSide = "unstaged" | "staged";

/** The sides of a change that have a diff, the one not staged first. */
export function sidesOf(c: Change): DiffSide[] {
  const sides: DiffSide[] = [];
  if (untracked(c) || (c.worktree !== "" && c.worktree !== ".")) sides.push("unstaged");
  if (hasStaged(c)) sides.push("staged");
  return sides;
}

/** What each hunk of a side's diff offers. A new file, a conflict and a staged
 * rename are staged or unstaged whole. */
export function hunkActions(c: Change, side: DiffSide): HunkAction[] {
  if (c.conflict || untracked(c)) return [];
  if (side === "staged") return c.from ? [] : ["unstage"];
  return ["stage", "revert"];
}

/** Where what a revert throws away can be found again. */
export const revertKept = "Local history keeps the file as it was if it is text under 1 MB.";

type RevertQuestion = { title: string; text: string; action: string; busy: string; danger: boolean };

// A change a revert takes out of the index and leaves on disk.
const onlyUnstaged = (c: Change) => c.index === "R" || c.worktree === "R" || c.index === "A" || c.index === "C" || c.worktree === "A";

/** What reverting this change does, as the question asked before it. */
export function revertText(c: Change): RevertQuestion {
  if (untracked(c)) {
    return { title: `Delete ${visible(c.path)}?`, text: `It is not in git. ${revertKept}`, action: "Delete", busy: "Deleting...", danger: true };
  }
  const renamed = c.index === "R" || c.worktree === "R";
  if (onlyUnstaged(c)) {
    const old = renamed && c.from ? ` ${c.from} is restored.` : "";
    return {
      title: `Unstage ${visible(c.path)}?`,
      text: `It is not in the last commit. This removes it from the index. The file stays on disk.${old}`,
      action: "Unstage",
      busy: "Unstaging...",
      danger: false,
    };
  }
  return { title: `Revert ${visible(c.path)}?`, text: `Its uncommitted changes are thrown away. ${revertKept}`, action: "Revert", busy: "Reverting...", danger: true };
}

/** What reverting several changes at once does, as the question asked before it. */
export function revertManyText(changes: Change[]): RevertQuestion {
  if (changes.length === 1) return revertText(changes[0]!);
  const deleted = changes.filter(untracked).length;
  const unstaged = changes.filter((c) => !untracked(c) && onlyUnstaged(c)).length;
  const reverted = changes.length - deleted - unstaged;
  // n files, and the verb that agrees with n.
  const files = (n: number, one: string, many: string) => (n === 1 ? `1 file ${one}` : `${n} files ${many}`);
  const said = [
    reverted > 0 && files(reverted, "goes back to the last commit.", "go back to the last commit."),
    unstaged > 0 && files(unstaged, "not in the last commit leaves the index and stays on disk.", "not in the last commit leave the index and stay on disk."),
    deleted > 0 && files(deleted, "not in git is deleted.", "not in git are deleted."),
    (reverted > 0 || deleted > 0) && "Local history keeps each text file under 1 MB as it was.",
  ].filter(Boolean);
  return { title: `Revert ${changes.length} files?`, text: said.join(" "), action: "Revert", busy: "Reverting...", danger: reverted > 0 || deleted > 0 };
}
