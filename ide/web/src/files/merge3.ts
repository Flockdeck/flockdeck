// A three-way merge in whole lines: the changes made on each side since a
// common base, both kept where they touch different lines, and marked as a
// conflict, as git marks one, where they change the same lines differently.
import { lineDiff } from "../editor/linediff.ts";
import { hasMarkers } from "../conflict/model.ts";

export interface Merged {
  text: string;
  conflicts: number;
}

/** What the conflict markers call each side and the base. */
export interface Names {
  ours: string;
  base: string;
  theirs: string;
}

interface Change {
  side: 0 | 1;
  fromA: number;
  toA: number;
  fromB: number;
  toB: number;
}

const linesOf = (text: string) => (text === "" ? [] : text.split(/(?<=\n)/));

/** A line that the next one cannot run on from. */
const ended = (s: string) => (s === "" || s.endsWith("\n") ? s : s + "\n");

/**
 * ours and theirs merged from base; undefined when there are too many
 * distinct lines to diff, and "marked" when one of the three already has
 * conflict markers. Markers already in a text would show in the resolver as
 * conflicts of the merge's own, under the merge's side names, written by
 * whoever wrote that text.
 */
export function merge3(base: string, ours: string, theirs: string, names: Names): Merged | "marked" | undefined {
  if ([base, ours, theirs].some(hasMarkers)) return "marked";
  const b = linesOf(base);
  const sides = [linesOf(ours), linesOf(theirs)] as const;
  const diffs = sides.map((s) => lineDiff(b, s));
  if (!diffs[0] || !diffs[1]) return undefined;
  const changes: Change[] = diffs.flatMap((d, side) => d!.map((c) => ({ side: side as 0 | 1, fromA: c.fromA, toA: c.toA, fromB: c.fromB, toB: c.toB })));
  changes.sort((x, y) => x.fromA - y.fromA || x.toA - y.toA);
  // How far each side's lines have moved from base's, before the next change.
  const shift = [0, 0];
  let out = "";
  let at = 0;
  let conflicts = 0;
  for (let i = 0; i < changes.length; ) {
    // The changes that touch the same lines of base, or insert at one place.
    const group = [changes[i]!];
    let lo = changes[i]!.fromA;
    let hi = changes[i]!.toA;
    for (i++; i < changes.length; i++) {
      const c = changes[i]!;
      const touches = c.fromA < hi || (c.fromA === hi && (c.fromA === c.toA || lo === hi));
      if (!touches) break;
      group.push(c);
      hi = Math.max(hi, c.toA);
      lo = Math.min(lo, c.fromA);
    }
    out += b.slice(at, lo).join("");
    // Each side's text for base's lines lo to hi.
    const text = [0, 1].map((side) => {
      const own = group.filter((c) => c.side === side);
      const start = lo + shift[side]!;
      const delta = own.reduce((n, c) => n + (c.toB - c.fromB) - (c.toA - c.fromA), 0);
      shift[side]! += delta;
      return { changed: own.length > 0, text: sides[side as 0 | 1].slice(start, hi + shift[side]!).join("") };
    });
    const [o, t] = text as [(typeof text)[0], (typeof text)[0]];
    if (!t.changed || o.text === t.text) out += o.text;
    else if (!o.changed) out += t.text;
    else {
      conflicts++;
      out = ended(out);
      out += `<<<<<<< ${names.ours}\n${ended(o.text)}||||||| ${names.base}\n${ended(b.slice(lo, hi).join(""))}=======\n${ended(t.text)}>>>>>>> ${names.theirs}\n`;
    }
    at = hi;
  }
  out += b.slice(at).join("");
  return { text: out, conflicts };
}
