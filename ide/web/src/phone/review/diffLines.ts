export interface DiffLine {
  /** A change is told by its sign, not by colour alone. */
  sign: "+" | "−" | " " | "@";
  text: string;
}

/** The lines of a unified diff, without the file headings. */
export function diffLines(diff: string): DiffLine[] {
  const out: DiffLine[] = [];
  let inHunk = false;
  for (const line of diff.split("\n")) {
    if (line.startsWith("@@")) {
      inHunk = true;
      out.push({ sign: "@", text: line });
    } else if (line.startsWith("diff ")) inHunk = false;
    else if (inHunk && /^[-+ ]/.test(line)) out.push({ sign: line[0] === "-" ? "−" : (line[0] as "+" | " "), text: line.slice(1) });
  }
  return out;
}

export const counts = (lines: DiffLine[]): string =>
  `+${lines.filter((l) => l.sign === "+").length} −${lines.filter((l) => l.sign === "−").length}`;
