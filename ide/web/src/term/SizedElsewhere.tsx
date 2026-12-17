// Under a terminal another window sizes: says so, and offers to fit it to this
// window without typing into it, so a long answer can be read here.
import { Button } from "../controls/index.ts";
import type { Held } from "./held.ts";

/** held: the terminal, once it is mounted. canType: this window may size it. */
export function SizedElsewhere(p: { held: Pick<Held, "takeSize"> | undefined; canType: boolean }) {
  return (
    <p class="term-sized muted">
      Sized by another window, so its lines may wrap early or run past the edge here.
      {p.canType && p.held && (
        <>
          {" "}
          <Button variant="link" small onClick={() => p.held!.takeSize()}>
            Fit to this window
          </Button>
        </>
      )}
    </p>
  );
}
