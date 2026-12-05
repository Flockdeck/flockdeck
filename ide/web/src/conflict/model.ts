// The conflicts git marked in a file's text.

export interface Hunk {
  /** Offsets of the whole marked block in the text, end exclusive. */
  start: number;
  end: number;
  ours: string;
  theirs: string;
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

export function keep(text: string, h: Hunk, side: "ours" | "theirs" | "both"): string {
  if (h.ambiguous) return text;
  const kept = side === "ours" ? h.ours : side === "theirs" ? h.theirs : h.ours + h.theirs;
  return text.slice(0, h.start) + kept + text.slice(h.end);
}
