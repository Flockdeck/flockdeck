// Words a screen reader is told about things that happen out of view, such as
// a run or a test run ending, whatever the terminal's screen reader mode.
// The terminal's own output is read only in that mode.
import { useStore } from "./store.ts";
import { Announce } from "../controls/Announce.tsx";
import { said } from "./spoken.ts";

export { announce } from "./spoken.ts";

/** The live region for announce. Drawn once per window. */
export function Announcer() {
  return <Announce text={useStore(said).text} />;
}
