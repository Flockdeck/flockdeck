// A list that moves under a finger: a tap meant for one row must not land on
// the row that moved into its place. For a short while after the rows move,
// their taps are held.
import { useLayoutEffect, useRef, useState } from "preact/hooks";

/** How long taps are held after the rows move, in milliseconds. */
export const holdMs = 800;

/** Whether the rows moved within holdMs. key names their order, and changes when they move. */
export function useMoved(key: string): boolean {
  const was = useRef(key);
  const [moved, setMoved] = useState(false);
  useLayoutEffect(() => {
    if (was.current === key) return;
    was.current = key;
    setMoved(true);
    const t = setTimeout(() => setMoved(false), holdMs);
    return () => clearTimeout(t);
  }, [key]);
  return moved;
}
