// The time, read again every so often while a view says how long ago something
// was. Views that read it at the same pace share one timer, so twenty rows
// that each say how long a session has waited tick together, and once.

import { useEffect, useState } from "preact/hooks";

const clocks = new Map<number, { listeners: Set<(now: number) => void>; timer: ReturnType<typeof setInterval> }>();

/** Calls tell with the time every `every` milliseconds, on a timer shared by all at that pace; returns the unsubscribe. */
export function tick(every: number, tell: (now: number) => void): () => void {
  let c = clocks.get(every);
  if (!c) {
    const listeners = new Set<(now: number) => void>();
    c = { listeners, timer: setInterval(() => listeners.forEach((l) => l(Date.now())), every) };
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
