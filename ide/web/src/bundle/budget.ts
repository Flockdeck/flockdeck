// How much script each way into the client downloads before it can show
// anything, and the most each may grow to. The build checks the limits
// (vite.config.ts) and fails when one is passed.

/** A built chunk: its file, the chunks it imports up front, and its size compressed as the host sends it. */
export type Chunk = { file: string; imports: readonly string[]; packed: number };

/** A way into the client: the chunk it starts from, as named in the source, and the most its first load may be, in bytes compressed. */
export type Budget = { label: string; start: string; limit: number };

const kb = 1024;

/**
 * The limits, each a little above the size at the last change that moved it.
 * The entry is what every page runs first; the desktop window and the phone
 * each load their own chunks after it.
 */
export const budgets: Budget[] = [
  { label: "The entry chunk", start: "index", limit: 66 * kb },
  { label: "The desktop window's first load", start: "Shell", limit: 152 * kb },
  { label: "The phone's first load", start: "PhoneShell", limit: 88 * kb },
];

/** The chunk named start (index matches index-hash.js) and every chunk it imports up front, at any depth. */
export function firstLoad(chunks: readonly Chunk[], start: string): Chunk[] | undefined {
  const byFile = new Map(chunks.map((c) => [c.file, c]));
  const name = (file: string) => file.slice(file.lastIndexOf("/") + 1).replace(/-[\w-]{8}\.js$/, "");
  const first = chunks.find((c) => name(c.file) === start);
  if (!first) return undefined;
  const seen = new Map<string, Chunk>();
  const visit = (c: Chunk) => {
    if (seen.has(c.file)) return;
    seen.set(c.file, c);
    for (const f of c.imports) {
      const next = byFile.get(f);
      if (next) visit(next);
    }
  };
  visit(first);
  return [...seen.values()];
}

/** What each budget measures, and a sentence for each one passed or with no chunk to measure. */
export function checkBudgets(chunks: readonly Chunk[], limits: readonly Budget[] = budgets): { sizes: { label: string; size: number }[]; over: string[] } {
  const sizes: { label: string; size: number }[] = [];
  const over: string[] = [];
  for (const b of limits) {
    const load = firstLoad(chunks, b.start);
    if (!load) {
      over.push(`${b.label} has no chunk named ${b.start}; the budget needs its new name.`);
      continue;
    }
    const size = load.reduce((n, c) => n + c.packed, 0);
    sizes.push({ label: b.label, size });
    if (size > b.limit) over.push(`${b.label} is ${(size / kb).toFixed(1)} KB compressed, past its budget of ${(b.limit / kb).toFixed(1)} KB.`);
  }
  return { sizes, over };
}
