// The conflicts git marked in a file's text.

import { eolOf, visible } from "../app/text.ts";

export interface Hunk {
  /** Offsets of the whole marked block in the text, end exclusive. */
  start: number;
  end: number;
  ours: string;
  theirs: string;
  /** What both sides started from, when git wrote it (diff3 style). */
  base?: string;
  /** What git named each side. */
  oursName: string;
  theirsName: string;
  /** The line the block starts on, from 1. */
  line: number;
  /** The sides cannot be told apart, so neither can be kept by button. */
  ambiguous: boolean;
}

const marker = (line: string, m: string) => line.startsWith(m) && /^(\s|$)/.test(line.slice(m.length));

/** The complete blocks of a text. A block missing its end is not one. */
export function hunks(text: string): Hunk[] {
  const out: Hunk[] = [];
  const lines = text.split(/(?<=\n)/);
  let at = 0;
  const offsets = lines.map((l) => (at += l.length) - l.length);
  for (let i = 0; i < lines.length; i++) {
    if (!marker(lines[i]!, "<<<<<<<")) continue;
    let end = i + 1;
    while (end < lines.length && !marker(lines[end]!, ">>>>>>>") && !marker(lines[end]!, "<<<<<<<")) end++;
    if (end >= lines.length || !marker(lines[end]!, ">>>>>>>")) continue;
    const body = lines.slice(i + 1, end);
    const base = body.findIndex((l) => marker(l, "|||||||"));
    // "=======" is also a Markdown heading underline. With two candidates there
    // is no telling which is git's.
    const seps = body.flatMap((l, n) => (n > base && l.trimEnd() === "=======" ? [n] : []));
    const sep = seps[0];
    if (sep === undefined) continue;
    out.push({
      start: offsets[i]!,
      end: offsets[end]! + lines[end]!.length,
      ours: body.slice(0, base >= 0 ? base : sep).join(""),
      theirs: body.slice(sep + 1).join(""),
      ...(base >= 0 ? { base: body.slice(base + 1, sep).join("") } : {}),
      oursName: lines[i]!.slice(7).trim(),
      theirsName: lines[end]!.slice(7).trim(),
      line: i + 1,
      ambiguous: seps.length > 1,
    });
    i = end;
  }
  return out;
}

/** Whether any marker is left, complete block or not. */
export const hasMarkers = (text: string): boolean => text.split("\n").some((l) => marker(l, "<<<<<<<") || marker(l, "|||||||") || marker(l, ">>>>>>>"));

/** Which lines of a block to keep: one side, what both started from, or both sides. */
/** A side's name as git wrote it on its marker line, with hidden characters
 * spelled out: whoever writes the file chooses it. */
export const sideName = (h: Hunk | undefined, side: "ours" | "theirs"): string =>
  visible(side === "ours" ? h?.oursName || "ours" : h?.theirsName || "theirs");

export type Kept = "ours" | "base" | "theirs" | "both";

/**
 * The two sides of a conflict as the window names them, each to be read in a
 * sentence ("Take main"): a branch or commit where it is known, not git's
 * "ours" and "theirs". note says what the sides are when that is not plain.
 */
export interface Sides {
  ours: string;
  theirs: string;
  note?: string;
}

/** A side's name as the title of its column: a phrase starts with a capital, a branch is left as it is. */
export const sideTitle = (name: string): string => (/^(the|your|their|commit|yours|theirs)\b/.test(name) ? name[0]!.toUpperCase() + name.slice(1) : name);

/** What is under way in the folder, as its status says it. */
export interface UnderWay {
  branch: string;
  mergeMessage?: string | undefined;
  operation?: string | undefined;
  progress?: { commit?: string | undefined } | undefined;
}

/**
 * The sides of a git conflict, from what is under way. In a merge, yours is
 * the branch checked out and theirs the one merged in, from git's message or
 * else the marker. A shelf or stash put back is named from git's labels. In a rebase git turns them round: "ours" is the new base
 * being built on and "theirs" your commit being replayed, which note says.
 */
export function sidesOf(w: UnderWay, h: Hunk | undefined): Sides {
  const marked = (name: string | undefined) => (name && name !== "HEAD" ? visible(name) : undefined);
  const commit = w.progress?.commit?.slice(0, 8);
  if (w.operation === "rebase")
    return {
      ours: "the new base",
      theirs: commit ? `your commit ${commit}` : "your commit",
      note: "A rebase replays your commits one at a time onto the new base: one side is the new base, the other the commit being replayed.",
    };
  // With nothing under way, git's labels say what was put back: a shelf, which git applies three ways, or a stash.
  if (!w.operation && !w.mergeMessage) {
    if (h?.oursName === "ours" && h.theirsName === "theirs") return { ours: "your files", theirs: "the shelf" };
    if (h?.oursName === "Updated upstream" && h.theirsName === "Stashed changes") return { ours: "your files", theirs: "the stash" };
  }
  const ours = w.branch ? visible(w.branch) : (marked(h?.oursName) ?? "your side");
  if (w.operation === "cherry-pick") return { ours, theirs: commit ? `commit ${commit}` : "the picked commit" };
  if (w.operation === "revert") return { ours, theirs: commit ? `the revert of ${commit}` : "the revert" };
  // "Merge branch 'side'", or for a pull "Merge branch 'main' of origin" or "... of <url>".
  const m = w.mergeMessage?.match(/^Merge (?:remote-tracking )?branch '([^']+)'(?: of (\S+))?/);
  const from = m?.[2] && (/^[\w.-]+$/.test(m[2]) ? `${m[2]}/${m[1]}` : `${m[1]} from ${m[2]}`);
  const theirs = m ? visible(from || m[1]!) : (marked(h?.theirsName) ?? "their side");
  return { ours, theirs };
}

export function keep(text: string, h: Hunk, side: Kept): string {
  if (h.ambiguous || (side === "base" && h.base === undefined)) return text;
  const kept = side === "ours" ? h.ours : side === "theirs" ? h.theirs : side === "base" ? h.base! : h.ours + h.theirs;
  return text.slice(0, h.start) + kept + text.slice(h.end);
}

/** The three panes of the merge editor. */
export type Pane = "left" | "mid" | "right";

/** Lines of a pane: the first, from 1, and how many. */
export interface Lines {
  start: number;
  count: number;
}

/**
 * A run of lines that the three panes show side by side: text outside any
 * block, the same in all three, or one block (its index in hunks), which is
 * yours on the left, the marked block in the middle and theirs on the right.
 */
export interface Segment {
  left: Lines;
  mid: Lines;
  right: Lines;
  block?: number;
}

/** What the merge editor shows beside the result: yours and theirs, and how their lines line up. */
export interface Panes {
  left: string;
  right: string;
  segments: Segment[];
  /** The line ending all three panes split on, the result's. */
  eol: string;
}

/** How many times sep is in s. */
const seps = (s: string, sep: string) => s.split(sep).length - 1;

/**
 * Lines of a pane's text as its editor splits them, on sep only, read one
 * run after another: where each run starts and how many lines it touches. A
 * run that starts after a line ending other than sep starts on the line the
 * last one ended on.
 */
function lineRuns(sep: string) {
  let at = 0;
  let line = 1;
  return (text: string, end: number): Lines => {
    const start = line;
    const last = end > at ? line + seps(text.slice(at, end - 1), sep) : start;
    line += seps(text.slice(at, end), sep);
    const count = end > at ? last - start + 1 : 0;
    at = end;
    return { start, count };
  };
}

/**
 * The result text as yours and theirs: each block taken as one side. Outside
 * the blocks still marked, all three are the same. A block whose sides cannot
 * be told apart is shown as it is in all three.
 */
export function panes(text: string): Panes {
  const eol = eolOf(text);
  const runs = { left: lineRuns(eol), mid: lineRuns(eol), right: lineRuns(eol) };
  let left = "";
  let right = "";
  let mid = 0;
  const segments: Segment[] = [];
  const add = (m: string, l: string, r: string, block?: number) => {
    left += l;
    right += r;
    mid += m.length;
    segments.push({
      left: runs.left(left, left.length),
      mid: runs.mid(text, mid),
      right: runs.right(right, right.length),
      ...(block === undefined ? {} : { block }),
    });
  };
  let from = 0;
  hunks(text).forEach((h, i) => {
    const before = text.slice(from, h.start);
    if (before) add(before, before, before);
    const marked = text.slice(h.start, h.end);
    if (h.ambiguous) add(marked, marked, marked, i);
    else add(marked, h.ours, h.theirs, i);
    from = h.end;
  });
  const rest = text.slice(from);
  if (rest) add(rest, rest, rest);
  return { left, right, segments, eol };
}

/** The line of pane to that sits beside line of pane from: the same line of its segment, or the segment's last. */
export function alignedLine(p: Panes, from: Pane, line: number, to: Pane): number {
  const s = p.segments.find((x) => line >= x[from].start && line < x[from].start + Math.max(1, x[from].count)) ?? p.segments.at(-1);
  if (!s) return 1;
  const offset = Math.max(0, line - s[from].start);
  return s[to].start + Math.min(offset, Math.max(0, s[to].count - 1));
}
