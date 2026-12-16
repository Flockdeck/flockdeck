// The git log: commits as the views show them.
import type { BranchList, CommitInfo, LineLogResult } from "../../../proto/ts/proto.ts";
import type { MenuItem } from "../app/bits.tsx";
import type { Tab } from "../app/layout.ts";
import { day } from "../app/time.ts";
import { baseOf } from "../files/paths.ts";
import { isScratch } from "../scratch/model.ts";
import { plural, visible } from "../app/text.ts";

/** A commit id as people read it. */
export const shortId = (id: string) => id.slice(0, 8);

/** A commit's author, the session that made it when that is known, and its
 * date, on one line. */
/** A merge commit says so before its byline, as a list of commits shows it. */
export const mergeMark = (c: Pick<CommitInfo, "parents">) => (c.parents.length > 1 ? `Merge of ${c.parents.length} branches · ` : "");

export const byline = (c: CommitInfo) => `${visible(c.author)}${c.session ? ` by ${c.session}` : ""}, ${whenText(c.date)}`;

/** A date, with the year when it is not this year's. */
export function whenText(iso: string, now = new Date()): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  return at.getFullYear() === now.getFullYear() ? day(at) : `${day(at)} ${at.getFullYear()}`;
}

type GitLogTab = Extract<Tab, { kind: "gitLog" }>;

/** What a git log lists, above it. */
export function logHeading(t: GitLogTab): string {
  const of = t.ref ? `Commits of ${t.ref}` : "Commits";
  if (t.path) return `${of} that changed ${visible(t.path)}`;
  return t.ref ? of : "Commits of this folder";
}

/** The choices of a branch pick: none, named first, then each branch. */
export const branchOptions = (b: BranchList, first: string) => [{ value: "", label: first }, ...b.branches.map((name) => ({ value: name, label: visible(name) }))];

export function gitLogTitle(t: GitLogTab): string {
  if (t.path) return `${visible(baseOf(t.path))} git log`;
  return t.ref ? `${t.ref} git log` : "Git log";
}

/** A file's histories, side by side in every menu of a file: the versions
 * Flockdeck kept of it, its commits, and the file as a branch has it. */
export const fileHistoryItems = (open: (t: Tab) => void, checkout: string, path: string, separated = false): MenuItem[] =>
  // A scratch file is in no repository and has no history.
  isScratch(checkout)
    ? []
    : [
        { label: "Local history", separated, run: () => open({ kind: "history", checkout, path }) },
        gitLogItem(open, checkout, path),
        { label: "Compare with branch...", run: () => open({ kind: "compareRef", checkout, path }) },
      ];

/** Lines of a file as a title says them: "line 3" or "lines 3-7". */
export const linesLabel = (start: number, end: number): string => (start === end ? `line ${start}` : `lines ${start}-${end}`);

/**
 * The item that shows the history of the lines picked in a file. The host
 * counts them in the file as saved, so with unsaved changes it waits for a save.
 */
export const lineHistoryItem = (open: (t: Tab) => void, checkout: string, path: string, start: number, end: number, unsaved = false): MenuItem => ({
  label: `Show history for ${linesLabel(start, end)}`,
  run: () => open({ kind: "lineHistory", checkout, path, start, end }),
  ...(unsaved && { disabled: true, hint: "Save first" }),
});

/** What a line history says of the lines it followed. */
export function lineHistoryNote(asked: { path: string; start: number; end: number }, res: Pick<LineLogResult, "start" | "end" | "uncommitted" | "renamedFrom" | "commits">): string {
  const what = `${linesLabel(asked.start, asked.end)} of ${visible(baseOf(asked.path))}`;
  const notes = [`The commits that changed ${what}, newest first: ${plural(res.commits.length, "commit")}.`];
  if (res.renamedFrom) notes.push(`The last commit has the file as ${visible(res.renamedFrom)}; the rename is not committed.`);
  if (res.start && (res.start !== asked.start || res.end !== asked.end)) notes.push(`The last commit has them as ${linesLabel(res.start, res.end ?? res.start)}.`);
  const n = res.uncommitted ?? 0;
  if (n) notes.push(`${n} of the lines ${n === 1 ? "is" : "are"} not committed, and ${n === 1 ? "has" : "have"} no history.`);
  return notes.join(" ");
}

/** The "Show git history" item, for a file or a checkout's change. */
export const gitLogItem = (open: (t: Tab) => void, checkout: string, path: string, separated = false): MenuItem => ({
  label: "Show git history",
  separated,
  run: () => open({ kind: "gitLog", checkout, path }),
});
