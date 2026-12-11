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

/** A bookmark on the line of p is taken off; otherwise one is put there. */
export function toggled(marks: readonly Place[], p: Place): Place[] {
  return marks.some((m) => sameLine(m, p)) ? marks.filter((m) => !sameLine(m, p)) : [...marks, { ...p, col: 1 }].slice(-maxPlaces * 4);
}

/** The bookmarked lines of a file. */
export const bookmarkLinesOf = (marks: readonly Place[], file: FilePlace): number[] => marks.filter((m) => sameFile(m, file)).map((m) => m.line);

/** The bookmarks with those of a file put on lines, which edits have moved them to. */
export function movedTo(marks: readonly Place[], file: FilePlace, lines: readonly number[]): Place[] {
  return [...marks.filter((m) => !sameFile(m, file)), ...lines.map((line) => ({ checkout: file.checkout, path: file.path, line, col: 1 }))];
}

/** What storage held, keeping only well-formed places. */
export function parsePlaces<T extends FilePlace>(text: string | null, lines: boolean): T[] {
  try {
    const v: unknown = JSON.parse(text ?? "[]");
    if (!Array.isArray(v)) return [];
    return v.filter(
      (p) =>
        typeof p?.checkout === "string" && typeof p?.path === "string" && (!lines || (Number.isInteger(p.line) && p.line > 0 && Number.isInteger(p.col) && p.col > 0)),
    ) as T[];
  } catch {
    return [];
  }
}
