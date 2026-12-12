import type { Change } from "../../../../proto/ts/proto.ts";
import type { DiffSide } from "../../../../proto/ts/proto.ts";
import { diffPieces } from "../../changes/diff.ts";
interface SignedLine {
  /** A change is told by its sign, not by colour alone. */
  sign: "+" | "−" | " " | "@";
  text: string;
  /** The line's number in the new file, or in the old one for a removed line. None on a hunk heading. */
  line?: number;
  side?: DiffSide;
}

/** The lines of a unified diff, without the file headings. */
export function diffLines(diff: string): SignedLine[] {
  const out: SignedLine[] = [];
  for (const p of diffPieces(diff)) {
    if (p.kind === "hunk") out.push({ sign: "@", text: p.line });
    else if (p.kind === "-") out.push({ sign: "−", text: p.text, line: p.old, side: "old" });
    else if (p.kind !== "file" && p.kind !== "index") out.push({ sign: p.kind, text: p.text, line: p.now, side: "new" });
  }
  return out;
}

export const counts = (lines: SignedLine[]): string =>
  `+${lines.filter((l) => l.sign === "+").length} −${lines.filter((l) => l.sign === "−").length}`;

/** What a changed file's row says of it, which a diff read before still matches while it is the same. */
export const changeMark = (c: Pick<Change, "path" | "from" | "index" | "worktree">) => `${c.from ?? ""}\n${c.index}${c.worktree}`;

/**
 * The changed files whose diffs are read again: those not read yet, those
 * whose status changed, and those written to since, as stale names them.
 */
export function diffsToRead(changes: readonly Change[], read: ReadonlyMap<string, string>, stale: ReadonlySet<string>): Change[] {
  return changes.filter((c) => read.get(c.path) !== changeMark(c) || stale.has(c.path));
}

/** Whether a path a files event names is the changed file at path, which is relative to its repository. */
export const namesChange = (event: string, path: string) => event === path || event.endsWith("/" + path);
