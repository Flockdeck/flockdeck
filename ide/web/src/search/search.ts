// The command box's matching, and the reading of text search results.
import { MaxSearchResults, type SearchHit } from "../../../proto/ts/proto.ts";
import type { HostStream, Transport } from "../net/transport.ts";

export const chips = ["Everything", "Files", "Symbols", "Sessions", "Actions", "Text in files"] as const;
export type Chip = (typeof chips)[number];

/** Lower is better; undefined does not match. Letters must appear in order. */
export function score(query: string, text: string): number | undefined {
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

/** ":42" goes to a line of the open file. */
export const lineQuery = (q: string) => (/^:\d+$/.test(q) ? Number(q.slice(1)) : undefined);

export interface TextSearch {
  cancel(): void;
}

export type SearchState = "running" | "done" | { error: string };

export function textSearch(
  transport: Transport,
  params: { projectId: string; checkout: string; query: string; caseSensitive: boolean },
  update: (hits: SearchHit[], state: SearchState) => void,
): TextSearch {
  let stream: HostStream | undefined;
  let cancelled = false;
  const hits: SearchHit[] = [];
  const decoder = new TextDecoder();
  let rest = "";
  const report = (state: SearchState) => {
    if (!cancelled) update([...hits], state);
  };
  report("running");
  transport.call("files.search", params).then(
    (r) => {
      stream = transport.stream(r.stream);
      if (cancelled) return stream.cancel();
      stream.onData((chunk) => {
        const lines = (rest + decoder.decode(chunk, { stream: true })).split("\n");
        rest = lines.pop()!;
        for (const line of lines) {
          if (line && hits.length < MaxSearchResults) hits.push(JSON.parse(line) as SearchHit);
        }
        report("running");
      });
      stream.done.then(
        () => report("done"),
        (e: Error) => report({ error: e.message }),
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
