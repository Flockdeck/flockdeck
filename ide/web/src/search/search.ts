// The command box's matching, and the reading of text search results.
import { MaxSearchResults, type CheckoutParams, type FindParams, type SearchHit, type SearchParams, type StreamResult } from "../../../proto/ts/proto.ts";
import type { HostStream, Transport } from "../net/transport.ts";

export const chips = ["Everything", "Files", "Symbols", "Sessions", "Actions", "Text in files"] as const;
/** Lists a key opens the box on. The filters show one only while it is open. */
export const lists = ["Recent files", "Recent locations", "Bookmarks"] as const;
export type Chip = (typeof chips)[number] | (typeof lists)[number];

/** Whether t[i] starts a word: the first letter, one after a separator, or a capital after a small letter. */
const wordStart = (text: string, i: number) => i === 0 || /[/\\_\-. ]/.test(text[i - 1]!) || (/[A-Z]/.test(text[i]!) && /[a-z]/.test(text[i - 1]!));

/** Whether the letters of q, from k, appear in order in t from at. */
function follows(q: string, k: number, t: string, at: number): boolean {
  for (; k < q.length; k++) {
    at = t.indexOf(q[k]!, at);
    if (at < 0) return false;
    at++;
  }
  return true;
}

/**
 * The letters of q in order in t, from from: the gaps between them less a
 * bonus for each that starts a word, so "ctrl" finds controller.ts before
 * a path that only has those letters scattered. Undefined if they are not there.
 */
function fuzzy(q: string, text: string, t: string, from: number): number | undefined {
  if (!follows(q, 0, t, from)) return undefined;
  let at = from;
  let cost = 0;
  for (let k = 0; k < q.length; k++) {
    const c = q[k]!;
    let next = t.indexOf(c, at);
    // A later start of a word with this letter is taken when the rest still follows it.
    for (let w = next; w >= 0; w = t.indexOf(c, w + 1)) {
      if (wordStart(text, w) && follows(q, k + 1, t, w + 1)) {
        next = w;
        break;
      }
    }
    cost += next - at - (wordStart(text, next) ? 3 : 0);
    at = next + 1;
  }
  return cost;
}

/** Lower is better; undefined does not match. Letters must appear in order. */
function score(query: string, text: string): number | undefined {
  const q = query.toLowerCase();
  const t = text.toLowerCase();
  if (q === "") return 0;
  const name = t.lastIndexOf("/") + 1;
  const inName = t.indexOf(q, name);
  if (inName >= 0) return (inName === name ? 0 : 10) + t.length / 1000;
  if (t.includes(q)) return 100 + t.length / 1000;
  // All in the file's name beats spread over its folders.
  const named = fuzzy(q, text, t, name);
  if (named !== undefined) return 500 + named + t.length / 1000;
  const anywhere = fuzzy(q, text, t, 0);
  return anywhere === undefined ? undefined : 1000 + anywhere + t.length / 1000;
}

/** A score below this is a strong match: the query whole, or each of its words starting one. */
const strong = 500;

const wordsOf = (t: string) => t.split(/[^a-z0-9]+/).filter(Boolean);

/**
 * The fewest pieces, each the first letters of a word of ts from from, that
 * spell q from k in order, as "gts" is Go to symbol. Undefined if none do.
 */
function initials(q: string, ts: string[], k = 0, from = 0): number | undefined {
  for (let j = from; j < ts.length; j++) {
    for (let len = Math.min(q.length - k, ts[j]!.length); len > 0; len--) {
      if (!ts[j]!.startsWith(q.slice(k, k + len))) continue;
      if (k + len === q.length) return 1;
      const rest = initials(q, ts, k + len, j + 1);
      if (rest !== undefined) return rest + 1;
    }
  }
  return undefined;
}

/**
 * How well query names a text of words, such as an action's name: lower is
 * better, undefined no match. The text starting with the query; then each word
 * of the query starting a word of the text, in order, whole words before
 * parts; then the query inside a word; then the query as the first letters of
 * words in turn. Letters scattered inside words do not name prose.
 */
function proseScore(query: string, text: string): number | undefined {
  const q = query.trim().toLowerCase();
  const t = text.toLowerCase();
  if (q === "") return 0;
  const tail = t.length / 1000;
  if (t.startsWith(q)) return tail;
  const qs = wordsOf(q);
  const ts = wordsOf(t);
  let at = 0;
  let parts = 0;
  for (const w of qs) {
    const i = ts.findIndex((x, j) => j >= at && x.startsWith(w));
    if (i < 0) {
      parts = -1;
      break;
    }
    if (ts[i] !== w) parts++;
    at = i + 1;
  }
  if (qs.length > 0 && parts >= 0) return 10 + parts + tail;
  if (t.includes(q)) return 100 + tail;
  const pieces = initials(qs.join(""), ts);
  return pieces === undefined ? undefined : strong + pieces + tail;
}

/** Each item that matches, with its score, best first. */
function scored<T>(query: string, items: T[], text: (item: T) => string, boost?: (item: T) => number, prose = false): { item: T; s: number }[] {
  return items
    .map((item) => {
      const s = (prose ? proseScore : score)(query, text(item));
      return { item, s: s === undefined ? undefined : s - (boost?.(item) ?? 0) };
    })
    .filter((x): x is { item: T; s: number } => x.s !== undefined)
    .sort((a, b) => a.s - b.s);
}

/**
 * The items that match, best first, up to limit. boost lowers an item's score,
 * as recent files are put ahead of others that match as well; it is kept
 * small, so it orders matches of one kind and does not lift a weak match over
 * a strong one.
 */
export function rank<T>(query: string, items: T[], text: (item: T) => string, limit = 50, boost?: (item: T) => number): T[] {
  return scored(query, items, text, boost)
    .slice(0, limit)
    .map((x) => x.item);
}

/** One kind of result in the command box: what is searched, and the rows it makes. */
export interface Section<T, R> {
  items: T[];
  text: (item: T) => string;
  rows: (ranked: T[]) => R[];
  limit?: number;
  /** Puts some items ahead of those that match as well, at most 9 points. */
  boost?: (item: T) => number;
  /** Its texts are names in words, such as actions', which scattered letters do not match. */
  prose?: boolean;
}

/**
 * The rows of several kinds, each kind ranked on its own and the kinds in the
 * order of their best match, so an action named by the query is not put below
 * a session whose name only has its letters in order. Ties keep the order given.
 */
export function sections<R>(query: string, list: Section<any, R>[]): R[] {
  const all = list.map((s) => scored(query, s.items, s.text, s.boost, s.prose));
  // Once any kind has a strong match, letters merely in order are left out.
  const floor = all.some((m) => m.length > 0 && m[0]!.s < strong) ? strong : Infinity;
  return list
    .map((s, i) => {
      const kept = all[i]!.filter((x) => x.s < floor).slice(0, s.limit ?? 50);
      return { rows: s.rows(kept.map((x) => x.item)), best: kept[0]?.s ?? Infinity, i };
    })
    .sort((a, b) => a.best - b.best || a.i - b.i)
    .flatMap((s) => s.rows);
}

/**
 * Where a text search matched in a hit's line, from and to, to mark it. The
 * column is the host's, from 1; a long line is cut around its match, so when
 * no match starts there the first one is taken. Undefined for a pattern this
 * browser reads differently from the host.
 */
export function hitMatch(text: string, col: number, q: Pick<SearchParams, "query" | "caseSensitive" | "regex" | "wholeWord">): [number, number] | undefined {
  let re: RegExp;
  try {
    const source = q.regex ? q.query : q.query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    re = new RegExp(q.wholeWord ? `\\b(?:${source})\\b` : source, q.caseSensitive ? "g" : "gi");
  } catch {
    return undefined;
  }
  let first: [number, number] | undefined;
  for (const m of text.matchAll(re)) {
    if (!m[0]) continue;
    const span: [number, number] = [m.index, m.index + m[0].length];
    if (m.index === col - 1) return span;
    first ??= span;
  }
  return first;
}

/** ":42" goes to a line of the open file. */
export const lineQuery = (q: string) => (/^:\d+$/.test(q) ? Number(q.slice(1)) : undefined);

interface TextSearch {
  cancel(): void;
}

/** error: why it failed, as thrown; a view says it with errorText. */
export type SearchState = "running" | "done" | { error: unknown };

/** What a text search says once the host stopped at its most results. */
export const capText = `More than ${MaxSearchResults} results. Narrow the search.`;
/** Whether a text search's hits reached the host's cap. */
export const capped = (hits: readonly SearchHit[]) => hits.length >= MaxSearchResults;

/** A text search's hits by file, each file once in the order first found, its hits by line. */
export function byFile(hits: readonly SearchHit[]): { path: string; hits: SearchHit[] }[] {
  const files = new Map<string, SearchHit[]>();
  for (const h of hits) files.set(h.path, [...(files.get(h.path) ?? []), h]);
  return [...files].map(([path, list]) => ({ path, hits: list.sort((a, b) => a.line - b.line || a.col - b.col) }));
}

/** Searches the text of a checkout's files. */
export const textSearch = (transport: Transport, params: SearchParams, update: (hits: SearchHit[], state: SearchState) => void): TextSearch =>
  jsonLines(transport, () => transport.call("files.search", params), MaxSearchResults, update);

/** Finds the TODO items of a checkout. */
export const todoSearch = (transport: Transport, params: CheckoutParams, update: (hits: SearchHit[], state: SearchState) => void): TextSearch =>
  jsonLines(transport, () => transport.call("files.todos", params), MaxSearchResults, update);

/**
 * Finds the files of a checkout whose paths have the letters of the query in
 * order, those git tracks first, up to limit.
 */
export const fileFind = (transport: Transport, params: FindParams, limit: number, update: (paths: string[], state: SearchState) => void): TextSearch =>
  jsonLines(transport, () => transport.call("files.find", params), limit, update);

/** Reads the JSON lines of a stream start begins, up to limit, telling update of each. */
function jsonLines<T>(transport: Transport, start: () => Promise<StreamResult>, limit: number, update: (items: T[], state: SearchState) => void): TextSearch {
  let stream: HostStream | undefined;
  let cancelled = false;
  // The cap was reached: the host is told to stop, and nothing more is read.
  let full = false;
  const hits: T[] = [];
  const decoder = new TextDecoder();
  let rest = "";
  const report = (state: SearchState) => {
    if (!cancelled) update([...hits], state);
  };
  report("running");
  start().then(
    (r) => {
      stream = transport.stream(r.stream);
      if (cancelled) return stream.cancel();
      const s = stream;
      stream.onData((chunk) => {
        if (full) return;
        const lines = (rest + decoder.decode(chunk, { stream: true })).split("\n");
        rest = lines.pop()!;
        for (const line of lines) {
          if (!line || hits.length >= limit) continue;
          try {
            hits.push(JSON.parse(line) as T);
          } catch (e) {
            console.error("A search result could not be read", e);
          }
        }
        if (hits.length >= limit) {
          full = true;
          s.cancel();
          return report("done");
        }
        report("running");
      });
      stream.done.then(
        () => {
          // The connection keeps a stream, and this one its hits, until both
          // sides have closed it.
          s.close();
          if (!full) report("done");
        },
        (e: unknown) => !full && report({ error: e }),
      );
    },
    (e: unknown) => report({ error: e }),
  );
  return {
    cancel() {
      cancelled = true;
      stream?.cancel();
    },
  };
}
