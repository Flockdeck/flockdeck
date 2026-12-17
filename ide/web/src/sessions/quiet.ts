// The lines over an open session read its limit, its helpers, whether it is
// stuck and what is queued, and none of what a working session changes at
// each tool it runs. Each tool was a session.changed that drew the terminal
// and every line again.
import type { ComponentType } from "preact";
import type { Session } from "../../../proto/ts/proto.ts";
import { memo } from "../app/memo.ts";
import { shallowEqual } from "../app/store.ts";

/** What a working session changes at each tool it runs. */
const activity = new Set<string>(["tool", "filesTouched", "writes"]);

/**
 * Whether a and b differ in nothing but activity. The host sends each change
 * whole, so a list or object in it, such as its limit, is a new one each
 * time and is compared by what it holds.
 */
export function sameButActivity(a: Session, b: Session): boolean {
  if (a === b) return true;
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
  for (const k of keys) {
    if (activity.has(k)) continue;
    const x = (a as unknown as Record<string, unknown>)[k];
    const y = (b as unknown as Record<string, unknown>)[k];
    if (Object.is(x, y)) continue;
    if (typeof x !== "object" || typeof y !== "object" || x === null || y === null || JSON.stringify(x) !== JSON.stringify(y)) return false;
  }
  return true;
}

/** c, drawn again for its session only when more than its activity changed. */
export function quietOnActivity<P extends { session: Session }>(c: ComponentType<P>): ComponentType<P> {
  return memo(c, (a, b) => {
    const { session: sa, ...ra } = a;
    const { session: sb, ...rb } = b;
    return sameButActivity(sa, sb) && shallowEqual(ra, rb);
  });
}
