// Diffs in whole lines, for carrying what is on a line across a new text.
import { diff } from "@codemirror/merge";

/** How long a diff may take before it settles for a rougher answer, in milliseconds. */
const timeout = 200;

/**
 * The changes from lines a to lines b, in whole lines: each distinct line is
 * one character, so that the diff cannot cut a line in two. Undefined past the
 * characters there are to use.
 */
export function lineDiff(a: readonly string[], b: readonly string[]) {
  const ids = new Map<string, string>();
  const code = (line: string) => {
    let c = ids.get(line);
    if (c === undefined) {
      const n = 0x100 + ids.size;
      // Past the surrogates, which come in pairs.
      c = String.fromCharCode(n < 0xd800 ? n : n + 0x800);
      ids.set(line, c);
    }
    return c;
  };
  if (new Set([...a, ...b]).size > 0xff00 - 0x900) return undefined;
  return diff(a.map(code).join(""), b.map(code).join(""), { timeout });
}
