// What shows while a view loads: nothing at first, then that it is loading.
import { Placeholder } from "../controls/Notes.tsx";
import { useDelayed } from "./ctx.ts";
import { ReadFailed, type Failed } from "./ReadFailed.tsx";

/** With load, once its read has waited long, says so under the text and offers Try again. */
export function Loading(p: { text: string; load?: Failed }) {
  // A status, so a screen reader says what is loading when it takes a while.
  if (!useDelayed()) return null;
  return (
    <>
      <Placeholder status>{p.text}</Placeholder>
      {p.load?.slow && <ReadFailed load={p.load} />}
    </>
  );
}
