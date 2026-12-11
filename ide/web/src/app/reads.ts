// Keeping what views read from the host down when the host is busy: reads
// asked for together are made once, and a view reads once for a burst of
// events.

/** Within this, after a read an event asked for, more events read once. */
export const followGap = 250;

const flying = new WeakMap<object, Map<string, Promise<unknown>>>();

/**
 * The read named key, shared with any other view of owner that asks for it
 * while it is under way. A read asked for after it ends is made again.
 */
export function shared<T>(owner: object, key: string, read: () => Promise<T>): Promise<T> {
  let reads = flying.get(owner);
  if (!reads) flying.set(owner, (reads = new Map()));
  const under = reads.get(key);
  if (under) return under as Promise<T>;
  const p = read().finally(() => reads.delete(key));
  reads.set(key, p);
  return p;
}

// Reads that fall due together start in one task, so that those of one
// thing share a call before any reply comes.
let due: (() => void)[] = [];
function start(run: () => void): void {
  if (due.length === 0) {
    setTimeout(() => {
      const now = due;
      due = [];
      now.forEach((f) => f());
    }, 0);
  }
  due.push(run);
}

export interface Coalesced {
  /** Asks for a read: at once when the last was gap ago, else once when it is. */
  soon(): void;
  stop(): void;
}

/**
 * Reads for events: the first of a burst reads at once, and those that come
 * while it is under way, or within gap ms of it, read once more after.
 */
export function coalesce(run: () => Promise<unknown>, gap: number, now = () => Date.now()): Coalesced {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let last = -Infinity;
  let busy = false;
  let again = false;
  let stopped = false;
  const fire = async () => {
    timer = undefined;
    if (stopped) return;
    busy = true;
    last = now();
    try {
      await run();
    } finally {
      busy = false;
      if (again && !stopped) {
        again = false;
        soon();
      }
    }
  };
  const soon = () => {
    if (stopped || timer !== undefined) return;
    if (busy) {
      again = true;
      return;
    }
    timer = setTimeout(() => start(() => void fire()), Math.max(0, last + gap - now()));
  };
  return {
    soon,
    stop: () => {
      stopped = true;
      clearTimeout(timer);
    },
  };
}

/** The parts of a page that say whether it is shown. */
export interface ShownPage {
  visibilityState: string;
  addEventListener(type: "visibilitychange", listener: () => void): void;
  removeEventListener(type: "visibilitychange", listener: () => void): void;
}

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
