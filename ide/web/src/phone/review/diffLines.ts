import { diffPieces } from "../../changes/diff.ts";
export interface SignedLine {
  /** A change is told by its sign, not by colour alone. */
  sign: "+" | "−" | " " | "@";
  text: string;
}

/** The lines of a unified diff, without the file headings. */
export function diffLines(diff: string): SignedLine[] {
  const out: SignedLine[] = [];
  for (const p of diffPieces(diff)) {
    if (p.kind === "hunk") out.push({ sign: "@", text: p.line });
    else if (p.kind !== "file") out.push({ sign: p.kind === "-" ? "−" : p.kind, text: p.text });
  }
  return out;
}

export const counts = (lines: SignedLine[]): string =>
  `+${lines.filter((l) => l.sign === "+").length} −${lines.filter((l) => l.sign === "−").length}`;
