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
