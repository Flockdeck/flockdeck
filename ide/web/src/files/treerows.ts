// The file tree as one list of rows, top to bottom, so that a long one can be
// drawn a screenful at a time.
import type { Entry } from "../../../proto/ts/proto.ts";
import { join } from "./paths.ts";
import { visible } from "../app/text.ts";

/** A folder's entries as read, or why it could not be. */
export type Listing = Entry[] | { error: string };

/** A name being typed: a new file or folder in dir, or a new name for path. */
export type Edit = { kind: "file" | "dir"; dir: string } | { kind: "rename"; path: string };

/** One row of the tree under the project's own row. */
export type TreeLine =
  | { kind: "entry"; path: string; entry: Entry; dir: string; depth: number; isDir: boolean; expanded: boolean; place: number; of: number }
  | { kind: "loading"; dir: string; depth: number }
  | { kind: "truncated"; dir: string; depth: number }
  | { kind: "error"; dir: string; depth: number; text: string }
  | { kind: "new"; dir: string; depth: number }
  | { kind: "rename"; path: string; dir: string; depth: number };

/** The key of a line, the same across reads. */
export const lineKey = (l: TreeLine): string => (l.kind === "entry" || l.kind === "rename" ? l.path : `${l.kind} ${l.dir}`);

/** The rows under dir, which is open, and under each open folder in it. */
export function treeLines(dirs: Record<string, Listing>, open: ReadonlySet<string>, truncated: ReadonlySet<string>, edit: Edit | undefined, dir = "", depth = 1): TreeLine[] {
  const lines: TreeLine[] = [];
  const add = (dir: string, depth: number) => {
    const listed = dirs[dir];
    if (!listed) return void lines.push({ kind: "loading", dir, depth });
    if (!Array.isArray(listed)) return void lines.push({ kind: "error", dir, depth, text: listed.error });
    if (edit && edit.kind !== "rename" && edit.dir === dir) lines.push({ kind: "new", dir, depth });
    listed.forEach((entry, i) => {
      const path = join(dir, entry.name);
      if (edit?.kind === "rename" && edit.path === path) return void lines.push({ kind: "rename", path, dir, depth });
      const isDir = entry.kind === "dir" || entry.target === "dir";
      const expanded = isDir && open.has(path);
      lines.push({ kind: "entry", path, entry, dir, depth, isDir, expanded, place: i + 1, of: listed.length });
      if (expanded) add(path, depth + 1);
    });
    if (truncated.has(dir)) lines.push({ kind: "truncated", dir, depth });
  };
  add(dir, depth);
  return lines;
}

/** What the tree says when the folder it shows is no longer on the disk. */
export const goneText = (folder: string): string => `${visible(folder)} is not there any more. Put the folder back, or close the project from Projects.`;
