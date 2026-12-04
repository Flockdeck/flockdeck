// A unified diff as two columns.
import type { Change } from "../../../proto/ts/proto.ts";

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

export function sideBySide(diff: string): Row[] {
  const rows: Row[] = [];
  let old = 0;
  let now = 0;
  let inHunk = false;
  let removed: Cell[] = [];
  let added: Cell[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) rows.push({ left: removed[i], right: added[i] });
    removed = [];
    added = [];
  };
  for (const line of diff.split("\n")) {
    const head = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(line);
    if (head) {
      flush();
      inHunk = true;
      old = Number(head[1]);
      now = Number(head[2]);
      rows.push({ hunk: line });
    } else if (!inHunk) {
      continue;
    } else if (line.startsWith("-")) {
      removed.push({ line: old++, text: line.slice(1), changed: true });
    } else if (line.startsWith("+")) {
      added.push({ line: now++, text: line.slice(1), changed: true });
    } else if (line.startsWith(" ")) {
      flush();
      rows.push({ left: { line: old++, text: line.slice(1), changed: false }, right: { line: now++, text: line.slice(1), changed: false } });
    } else if (line.startsWith("diff ")) {
      flush();
      inHunk = false;
    }
  }
  flush();
  return rows;
}

export const untracked = (c: Change) => c.index === "?" || c.worktree === "?";

/** The word shown beside a changed file in the tree. */
export const changeWord = (c: Change) => (c.conflict ? "conflict" : "changed");

/** What reverting this change does, as the question asked before it. */
export function revertText(c: Change): { title: string; text: string; action: string; busy: string; danger: boolean } {
  if (untracked(c)) {
    return { title: `Delete ${c.path}?`, text: "It is not in git and cannot be recovered.", action: "Delete", busy: "Deleting...", danger: true };
  }
  const renamed = c.index === "R" || c.worktree === "R";
  if (renamed || c.index === "A" || c.index === "C" || c.worktree === "A") {
    const old = renamed && c.from ? ` ${c.from} is restored.` : "";
    return {
      title: `Unstage ${c.path}?`,
      text: `It is not in the last commit. It is taken out of the index and the file is kept.${old}`,
      action: "Unstage",
      busy: "Unstaging...",
      danger: false,
    };
  }
  return { title: `Revert ${c.path}?`, text: "Uncommitted changes in this file are lost.", action: "Revert", busy: "Reverting...", danger: true };
}
