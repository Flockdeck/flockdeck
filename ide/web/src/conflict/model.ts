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
}

const marker = (line: string, m: string) => line.startsWith(m) && /^(\s|$)/.test(line.slice(m.length));

/** The complete blocks of a text. A block missing its end is not one. */
export function hunks(text: string): Hunk[] {
  const out: Hunk[] = [];
  let at = 0;
  let part: "none" | "ours" | "base" | "theirs" = "none";
  let h: Hunk | undefined;
  const lines = text.split(/(?<=\n)/);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    if (marker(line, "<<<<<<<")) {
      h = { start: at, end: at, ours: "", theirs: "", oursName: line.slice(7).trim(), theirsName: "", line: i + 1 };
      part = "ours";
    } else if (h && part === "ours" && marker(line, "|||||||")) part = "base";
    else if (h && (part === "ours" || part === "base") && line.trimEnd() === "=======") part = "theirs";
    else if (h && part === "theirs" && marker(line, ">>>>>>>")) {
      out.push({ ...h, end: at + line.length, theirsName: line.slice(7).trim() });
      h = undefined;
      part = "none";
    } else if (h && part === "ours") h.ours += line;
    else if (h && part === "theirs") h.theirs += line;
    at += line.length;
  }
  return out;
}

/** Whether any marker is left, complete block or not. */
export const hasMarkers = (text: string): boolean => text.split("\n").some((l) => marker(l, "<<<<<<<") || marker(l, "|||||||") || marker(l, ">>>>>>>"));

export function keep(text: string, h: Hunk, side: "ours" | "theirs" | "both"): string {
  const kept = side === "ours" ? h.ours : side === "theirs" ? h.theirs : h.ours + h.theirs;
  return text.slice(0, h.start) + kept + text.slice(h.end);
}
