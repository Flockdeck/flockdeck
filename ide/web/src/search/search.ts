// The command box's matching, and the reading of text search results.
import { MaxSearchResults, type CheckoutParams, type SearchHit, type SearchParams, type StreamResult } from "../../../proto/ts/proto.ts";
import type { HostStream, Transport } from "../net/transport.ts";

export const chips = ["Everything", "Files", "Symbols", "Sessions", "Actions", "Text in files"] as const;
/** Lists a key opens the box on. The filters show one only while it is open. */
export const lists = ["Recent files", "Recent locations", "Bookmarks"] as const;
export type Chip = (typeof chips)[number] | (typeof lists)[number];

/** Lower is better; undefined does not match. Letters must appear in order. */
function score(query: string, text: string): number | undefined {
  const q = query.toLowerCase();
  const t = text.toLowerCase();
  if (q === "") return 0;
  const name = t.lastIndexOf("/") + 1;
  const inName = t.indexOf(q, name);
  if (inName >= 0) return (inName === name ? 0 : 10) + t.length / 1000;
  if (t.includes(q)) return 100 + t.length / 1000;
  let at = 0;
  let gaps = 0;
  for (const c of q) {
    const next = t.indexOf(c, at);
    if (next < 0) return undefined;
    gaps += next - at;
    at = next + 1;
  }
  return 1000 + gaps + t.length / 1000;
}

export function rank<T>(query: string, items: T[], text: (item: T) => string, limit = 50): T[] {
  return items
    .map((item) => ({ item, s: score(query, text(item)) }))
    .filter((x): x is { item: T; s: number } => x.s !== undefined)
    .sort((a, b) => a.s - b.s)
    .slice(0, limit)
    .map((x) => x.item);
}

/** One kind of result in the command box: what is searched, and the rows it makes. */
export interface Section<T, R> {
  items: T[];
  text: (item: T) => string;
  rows: (ranked: T[]) => R[];
  limit?: number;
}

/**
 * The rows of several kinds, each kind ranked on its own and the kinds in the
 * order of their best match, so an action named by the query is not put below
 * a session whose name only has its letters in order. Ties keep the order given.
 */
export function sections<R>(query: string, list: Section<any, R>[]): R[] {
  return list
    .map((s, i) => {
      const ranked = rank(query, s.items, s.text, s.limit);
      const best = ranked.length > 0 ? score(query, s.text(ranked[0])) ?? Infinity : Infinity;
      return { rows: s.rows(ranked), best, i };
    })
    .sort((a, b) => a.best - b.best || a.i - b.i)
    .flatMap((s) => s.rows);
}

/** What Find in files starts with: the selected text, if it is on one line. */
export const findQuery = (selected: string): string | undefined => (selected && !/[\r\n]/.test(selected) ? selected : undefined);

/** ":42" goes to a line of the open file. */
export const lineQuery = (q: string) => (/^:\d+$/.test(q) ? Number(q.slice(1)) : undefined);

interface TextSearch {
  cancel(): void;
}

export type SearchState = "running" | "done" | { error: string };

/** Searches the text of a checkout's files. */
export const textSearch = (transport: Transport, params: SearchParams, update: (hits: SearchHit[], state: SearchState) => void): TextSearch =>
  hitStream(transport, () => transport.call("files.search", params), update);

/** Finds the TODO items of a checkout. */
export const todoSearch = (transport: Transport, params: CheckoutParams, update: (hits: SearchHit[], state: SearchState) => void): TextSearch =>
  hitStream(transport, () => transport.call("files.todos", params), update);

/** Reads the hits of a search start begins, up to the cap, telling update of each. */
function hitStream(transport: Transport, start: () => Promise<StreamResult>, update: (hits: SearchHit[], state: SearchState) => void): TextSearch {
  let stream: HostStream | undefined;
  let cancelled = false;
  // The cap was reached: the host is told to stop, and nothing more is read.
  let full = false;
  const hits: SearchHit[] = [];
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
          if (!line || hits.length >= MaxSearchResults) continue;
          try {
            hits.push(JSON.parse(line) as SearchHit);
          } catch (e) {
            console.error("A search result could not be read", e);
          }
        }
        if (hits.length >= MaxSearchResults) {
          full = true;
          s.cancel();
          return report("done");
        }
        report("running");
      });
      stream.done.then(
        () => !full && report("done"),
        (e: Error) => !full && report({ error: e.message }),
      );
    },
    (e: Error) => report({ error: e.message }),
  );
  return {
    cancel() {
      cancelled = true;
      stream?.cancel();
    },
  };
}
