// Places in files, as plain values: where Back and Forward go, the files and
// places seen last, and bookmarks.

import { parseJSON } from "../app/storage.ts";

/** A caret position in a file of a checkout. Line and col count from 1. */
export interface Place {
  checkout: string;
  path: string;
  line: number;
  col: number;
  /** A bookmark's mnemonic: a digit or capital letter, at most one bookmark's. */
  mnemonic?: string;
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

/** Whether a character can be a bookmark's mnemonic. */
export const isMnemonic = (c: string) => /^[0-9A-Z]$/.test(c);

/** The bookmark a search of one character names by its mnemonic, in either case. */
export const markNamed = (marks: readonly Place[], query: string): Place | undefined =>
  query.length === 1 ? marks.find((m) => m.mnemonic === query.toUpperCase()) : undefined;

/**
 * The bookmarks with the one on p's line given the mnemonic, which no other
 * keeps; a line without a bookmark gets one. With none, the line's bookmark
 * keeps no mnemonic.
 */
export function withMnemonic(marks: readonly Place[], p: Place, mnemonic: string | undefined): Place[] {
  const plain = (m: Place): Place => ({ checkout: m.checkout, path: m.path, line: m.line, col: m.col });
  const others = marks.filter((m) => !sameLine(m, p)).map((m) => (mnemonic && m.mnemonic === mnemonic ? plain(m) : m));
  const mark: Place = { ...plain(p), col: 1, ...(mnemonic && { mnemonic }) };
  const i = marks.findIndex((m) => sameLine(m, p));
  if (i < 0) return [...others, mark].slice(-maxBookmarks);
  return [...others.slice(0, i), mark, ...others.slice(i)];
}

/** The bookmarks by file, the files and each file's lines in order. */
export function byFile(marks: readonly Place[]): (FilePlace & { marks: Place[] })[] {
  const files = new Map<string, FilePlace & { marks: Place[] }>();
  for (const m of marks) {
    const k = `${m.checkout}\n${m.path}`;
    const f = files.get(k) ?? files.set(k, { checkout: m.checkout, path: m.path, marks: [] }).get(k)!;
    f.marks.push(m);
  }
  const list = [...files.values()].sort((a, b) => a.checkout.localeCompare(b.checkout) || a.path.localeCompare(b.path));
  for (const f of list) f.marks.sort((a, b) => a.line - b.line);
  return list;
}

/** The bookmarked lines of a file, with their mnemonics. */
export const bookmarksOf = (marks: readonly Place[], file: FilePlace): { line: number; mnemonic?: string | undefined }[] =>
  marks.filter((m) => sameFile(m, file)).map((m) => ({ line: m.line, mnemonic: m.mnemonic }));

/**
 * The bookmarks with those of a file put on lines, which edits have moved them
 * to. Edits keep the marks in order, so with as many lines as marks each keeps
 * its mnemonic; when some went with their lines, a mnemonic stays only on a
 * line that did not move.
 */
export function movedTo(marks: readonly Place[], file: FilePlace, lines: readonly number[]): Place[] {
  const was = marks.filter((m) => sameFile(m, file)).sort((a, b) => a.line - b.line);
  const mnemonicAt = (line: number, i: number) => (was.length === lines.length ? was[i]!.mnemonic : was.find((m) => m.line === line)?.mnemonic);
  const moved = [...lines].sort((a, b) => a - b).map((line, i): Place => {
    const mnemonic = mnemonicAt(line, i);
    return { checkout: file.checkout, path: file.path, line, col: 1, ...(mnemonic && { mnemonic }) };
  });
  return [...marks.filter((m) => !sameFile(m, file)), ...moved];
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
  const v = parseJSON(text);
  if (!Array.isArray(v)) return [];
  const out: FilePlace[] = [];
  for (const p of v) {
    if (out.length === max) break;
    if (typeof p?.checkout !== "string" || typeof p?.path !== "string" || !p.path || p.path.length > maxPath || p.checkout.length > maxPath) continue;
    if (!lines) out.push({ checkout: p.checkout, path: p.path });
    else if (count(p.line) && count(p.col)) {
      const mnemonic = typeof p.mnemonic === "string" && isMnemonic(p.mnemonic) && !out.some((m) => (m as Place).mnemonic === p.mnemonic) ? { mnemonic: p.mnemonic } : {};
      out.push({ checkout: p.checkout, path: p.path, line: p.line, col: p.col, ...mnemonic } as Place);
    }
  }
  return out;
}
