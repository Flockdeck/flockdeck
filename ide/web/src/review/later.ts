// A long review draws each file's name, and the lines of only the files in
// sight of the diff's scroller and a margin past it. A file's lines are drawn
// once it comes near, and stay drawn. The keys that move between changes go
// by the files' lines as read, so they reach a file not yet drawn.
import type { DiffFile } from "./model.ts";

/** Reviews of more lines than this draw them as they come near; shorter ones, all at once. */
export const laterFrom = 1500;
/** About how many lines are drawn at once from the top, before the scroller is measured. */
export const firstLines = 300;
/** How far past the scroller's edges a file's lines are drawn, in px. */
export const drawMargin = 1200;
/** A file of more lines than this is folded: drawn only when asked for, not as it comes near. */
export const foldFrom = 1000;

/** How many lines each file shows: none for one not shown or marked viewed. */
export const linesOf = (files: readonly (DiffFile | undefined)[], viewed: (f: DiffFile) => boolean): number[] => files.map((f) => (f && !viewed(f) ? f.lines.length : 0));

/** Whether a review of these files draws their lines as they come near. */
export const drawsLater = (lines: readonly number[]): boolean => lines.reduce((a, b) => a + b, 0) > laterFrom;

/** How many files from the top are drawn before any is seen: enough for firstLines lines, and at least one. A folded file counts for none. */
export function drawnFirst(lines: readonly number[]): number {
  let sum = 0;
  for (let i = 0; i < lines.length; i++) {
    sum += lines[i]! > foldFrom ? 0 : lines[i]!;
    if (sum >= firstLines) return i + 1;
  }
  return lines.length;
}

/** A change: the file it is in, by its place in the list, and the line it starts on in that file. */
export interface ChangeAt {
  file: number;
  line: number;
}

/** Where each change starts, file by file, in the order the review lists them. */
export function changesOf(files: readonly (DiffFile | undefined)[]): ChangeAt[] {
  const out: ChangeAt[] = [];
  files.forEach((f, file) => f?.lines.forEach((l, line) => l && (line === 0 || f.lines[line - 1] === null) && out.push({ file, line })));
  return out;
}

const before = (a: ChangeAt, b: ChangeAt) => a.file < b.file || (a.file === b.file && a.line < b.line);

/**
 * The change step moves to from at: the first after it, or the last before
 * it, and its place among them. A name of a file stands before its lines;
 * nothing focused stands before the first file.
 */
export function stepChange(changes: readonly ChangeAt[], at: ChangeAt, step: 1 | -1): number {
  if (step === 1) return changes.findIndex((c) => before(at, c));
  for (let i = changes.length - 1; i >= 0; i--) if (before(changes[i]!, at)) return i;
  return -1;
}
