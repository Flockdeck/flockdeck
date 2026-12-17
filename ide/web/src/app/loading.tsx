// What shows while a view loads: nothing at first, then that it is loading,
// and once the machine has been slow to answer, that it is still waited for.
import { Placeholder } from "../controls/Notes.tsx";
import { useApp, useDelayed } from "./ctx.ts";

/** Said after a loading text once the machine has not answered for the window's stillWaiting. */
export const stillWaitingText = "Still waiting for the machine.";

/** waits: false where the view says it is still waiting itself, as Waiting and the first connection do. */
export function Loading(p: { text: string; waits?: boolean }) {
  // Without a window, as in some tests, a read is never called slow.
  const long = useApp()?.stillWaiting ?? Infinity;
  const shown = useDelayed();
  const late = useDelayed(p.waits === false ? Infinity : long);
  // A status, so a screen reader says what is loading when it takes a while, and when it is slow.
  return shown ? <Placeholder status>{late ? `${p.text} ${stillWaitingText}` : p.text}</Placeholder> : null;
}
