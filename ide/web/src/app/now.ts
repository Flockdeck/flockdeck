// The time, read again every so often while a view says how long ago something
// was. Views that read it at the same pace share one timer, so twenty rows
// that each say how long a session has waited tick together, and once.

import { useEffect, useState } from "preact/hooks";
import { watchHold } from "./store.ts";

const clocks = new Map<number, { listeners: Set<(now: number) => void>; timer: ReturnType<typeof setInterval> | undefined }>();

const start = (every: number, listeners: Set<(now: number) => void>) => setInterval(() => listeners.forEach((l) => l(Date.now())), every);

// While views are held, as in a hidden window, the clocks stop: nothing shows
// the time. Let go, each tells the time at once and goes on.
let stopped = false;
watchHold((held) => {
  stopped = held;
  for (const [every, c] of clocks) {
    clearInterval(c.timer);
    c.timer = held ? undefined : start(every, c.listeners);
    if (!held) c.listeners.forEach((l) => l(Date.now()));
  }
});

/** Calls tell with the time every `every` milliseconds, on a timer shared by all at that pace; returns the unsubscribe. */
export function tick(every: number, tell: (now: number) => void): () => void {
  let c = clocks.get(every);
  if (!c) {
    const listeners = new Set<(now: number) => void>();
    c = { listeners, timer: stopped ? undefined : start(every, listeners) };
    clocks.set(every, c);
  }
  c.listeners.add(tell);
  const held = c;
  return () => {
    held.listeners.delete(tell);
    if (held.listeners.size === 0) {
      clearInterval(held.timer);
      clocks.delete(every);
    }
  };
}

/** How many shared timers run: one for each pace in use. */
export const timersRunning = () => clocks.size;

/** Date.now(), read again every `every` milliseconds while on. */
export function useNow(on: boolean, every = 30_000): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!on) return;
    setNow(Date.now());
    return tick(every, setNow);
  }, [on, every]);
  return now;
}
