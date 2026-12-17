// The dot at the start of a row in More. It only lines the row up with the
// session rows: the row's words say what it is, so a screen reader skips it,
// where a session's dot is named with its state.
import type { Dot } from "../../sessions/model.ts";

export const RowDot = (p: { state: Dot }) => <span class={"dot dot-" + p.state} aria-hidden="true" />;
