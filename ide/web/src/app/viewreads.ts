// How views read on their own: now and then while the page is shown, and many
// at once. Apart from reads.ts, which the entry needs and these not.
import type { ShownPage } from "./reads.ts";

/** Calls tick every ms; returns what stops it. */
export type Every = (ms: number, tick: () => void) => () => void;

const every: Every = (ms, tick) => {
  const t = setInterval(tick, ms);
  return () => clearInterval(t);
};

/**
 * Reads now and then every ms while the page is shown. A hidden page, such
 * as a minimised window or a phone's tab in the background, reads nothing
 * until it is shown again, when it reads at once. Returns what stops it.
 */
export function pollWhileShown(page: ShownPage, read: () => void, ms: number, timer: Every = every): () => void {
  let stop: (() => void) | undefined;
  const changed = () => {
    if (page.visibilityState === "hidden") {
      stop?.();
      stop = undefined;
    } else if (!stop) {
      read();
      stop = timer(ms, read);
    }
  };
  page.addEventListener("visibilitychange", changed);
  changed();
  return () => {
    stop?.();
    page.removeEventListener("visibilitychange", changed);
  };
}

/**
 * Runs each(item) for every item, up to limit at once, so that many reads
 * share round trips without taking every request the host lets a connection
 * have in flight. Resolves when all have settled; each handles its own error.
 */
export async function eachAtOnce<T>(items: readonly T[], limit: number, each: (item: T) => Promise<void>): Promise<void> {
  let next = 0;
  const worker = async () => {
    while (next < items.length) await each(items[next++]!);
  };
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker));
}
