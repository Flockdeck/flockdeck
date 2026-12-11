// Places in files, as plain values: where Back and Forward go, the files and
// places seen last, and bookmarks.

/** A caret position in a file of a checkout. Line and col count from 1. */
export interface Place {
  checkout: string;
  path: string;
  line: number;
  col: number;
}

/** A file of a checkout. */
export interface FilePlace {
  checkout: string;
  path: string;
}

export const sameFile = (a: FilePlace, b: FilePlace) => a.checkout === b.checkout && a.path === b.path;
export const sameLine = (a: Place, b: Place) => sameFile(a, b) && a.line === b.line;

/** How many places each list keeps. */
export const maxPlaces = 50;

/** places with p first and no other on its line, at most maxPlaces. */
export function putFirst<T extends FilePlace>(places: readonly T[], p: T, same: (a: T, b: T) => boolean): T[] {
  return [p, ...places.filter((x) => !same(x, p))].slice(0, maxPlaces);
}

/** Where Back and Forward go: the newest place last. */
export interface Trail {
  back: Place[];
  forward: Place[];
}

export const emptyTrail = (): Trail => ({ back: [], forward: [] });

/** The caret jumped from a place: it is where Back goes, and Forward is forgotten. */
export function jumped(t: Trail, from: Place): Trail {
  const last = t.back.at(-1);
  const back = last && sameLine(last, from) ? t.back : [...t.back, from].slice(-maxPlaces);
  return { back, forward: [] };
}

/**
 * Steps back (-1) or forward (1) from the place the caret is at: the place to
 * go to and the trail after, or undefined when there is nowhere to go. A
 * place on the caret's line is passed over.
 */
export function step(t: Trail, at: Place | undefined, dir: -1 | 1): { to: Place; trail: Trail } | undefined {
  let from = dir < 0 ? [...t.back] : [...t.forward];
  let to = from.pop();
  while (to && at && sameLine(to, at)) to = from.pop();
  if (!to) return undefined;
  const other = dir < 0 ? t.forward : t.back;
  const kept = at ? [...other, at].slice(-maxPlaces) : other;
  return { to, trail: dir < 0 ? { back: from, forward: kept } : { back: kept, forward: from } };
}

/** How many bookmarks are kept. */
export const maxBookmarks = maxPlaces * 4;

/** A bookmark on the line of p is taken off; otherwise one is put there. */
export function toggled(marks: readonly Place[], p: Place): Place[] {
  return marks.some((m) => sameLine(m, p)) ? marks.filter((m) => !sameLine(m, p)) : [...marks, { ...p, col: 1 }].slice(-maxBookmarks);
}

/** The bookmarked lines of a file. */
export const bookmarkLinesOf = (marks: readonly Place[], file: FilePlace): number[] => marks.filter((m) => sameFile(m, file)).map((m) => m.line);

/** The bookmarks with those of a file put on lines, which edits have moved them to. */
export function movedTo(marks: readonly Place[], file: FilePlace, lines: readonly number[]): Place[] {
  return [...marks.filter((m) => !sameFile(m, file)), ...lines.map((line) => ({ checkout: file.checkout, path: file.path, line, col: 1 }))];
}

/** The longest path, and the furthest line or column, a stored place may have. */
const maxPath = 4096;
const maxLine = 10_000_000;

const count = (n: unknown): n is number => Number.isInteger(n) && (n as number) > 0 && (n as number) <= maxLine;

/**
 * What storage held: the first max well-formed places, each with only the
 * fields a place has. Anything else, damaged or not a list, is nothing.
 */
export function parsePlaces(text: string | null, lines: false, max: number): FilePlace[];
export function parsePlaces(text: string | null, lines: true, max: number): Place[];
export function parsePlaces(text: string | null, lines: boolean, max: number): FilePlace[] {
  let v: unknown;
  try {
    v = JSON.parse(text ?? "[]");
  } catch {
    return [];
  }
  if (!Array.isArray(v)) return [];
  const out: FilePlace[] = [];
  for (const p of v) {
    if (out.length === max) break;
    if (typeof p?.checkout !== "string" || typeof p?.path !== "string" || !p.path || p.path.length > maxPath || p.checkout.length > maxPath) continue;
    if (!lines) out.push({ checkout: p.checkout, path: p.path });
    else if (count(p.line) && count(p.col)) out.push({ checkout: p.checkout, path: p.path, line: p.line, col: p.col } as Place);
  }
  return out;
}
