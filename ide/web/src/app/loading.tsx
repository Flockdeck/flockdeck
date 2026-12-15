// What shows while a view loads: nothing at first, then that it is loading.
import { Placeholder } from "../controls/Notes.tsx";
import { useDelayed } from "./ctx.ts";

export function Loading(p: { text: string }) {
  // A status, so a screen reader says what is loading when it takes a while.
  return useDelayed() ? <Placeholder status>{p.text}</Placeholder> : null;
}
