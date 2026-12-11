// Counting component renders, by component name, for the performance tests.
// Counts do not depend on the machine; the times printed are for reading,
// not asserted.
import { options } from "preact";
import { act } from "preact/test-utils";
import { settled } from "./dom.ts";

// Component renders, by component name, while counting is on.
let counting = false;
const renders = new Map<string, number>();
const before = options.diffed;
options.diffed = (vnode) => {
  if (counting && typeof vnode.type === "function") {
    const name = (vnode.type as { displayName?: string; name: string }).displayName ?? vnode.type.name;
    // A memo's wrapper is diffed even when it skips its component; the component is what counts.
    if (!name.startsWith("Memo(")) renders.set(name, (renders.get(name) ?? 0) + 1);
  }
  before?.(vnode);
};
/**
 * Runs step n times, each in a synchronous act so that the renders and
 * effects it causes happen inside the timing, then lets the page settle.
 * The time is of that work only, not of the waits between steps.
 */
export async function measure(what: string, n: number, step: (i: number) => void): Promise<{ total: number; by: Map<string, number>; ms: number }> {
  renders.clear();
  counting = true;
  let ms = 0;
  for (let i = 0; i < n; i++) {
    const t = performance.now();
    act(() => step(i));
    ms += performance.now() - t;
  }
  counting = false;
  await settled();
  const by = new Map(renders);
  const total = [...by.values()].reduce((a, b) => a + b, 0);
  const top = [...by].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([n, c]) => `${n} ${c}`).join(", ");
  console.log(`PERF ${what}: ${ms.toFixed(0)} ms of work, ${total} renders (${top})`);
  return { total, by, ms };
}

/** For steps that wait on the host: the time includes those waits. */
export async function measureAsync(what: string, run: () => Promise<void>): Promise<Map<string, number>> {
  renders.clear();
  counting = true;
  const t = performance.now();
  await run();
  const ms = performance.now() - t;
  counting = false;
  const total = [...renders.values()].reduce((a, b) => a + b, 0);
  const top = [...renders].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([n, c]) => `${n} ${c}`).join(", ");
  console.log(`PERF ${what}: ${ms.toFixed(0)} ms with waits, ${total} renders (${top})`);
  return new Map(renders);
}

