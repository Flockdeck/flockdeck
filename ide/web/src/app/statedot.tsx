// A session's state as a dot, apart from bits.tsx so the phone's first load
// does not carry the rest.
import type { Dot } from "../sessions/model.ts";

/** A state dot. Its shape differs by state, and it is named. */
export function StateDot({ state }: { state: Dot }) {
  return <span class={"dot dot-" + state} role="img" aria-label={state} />;
}
