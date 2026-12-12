// Words a screen reader is told about things that happen out of view, such as
// a run or a test run ending, whatever the terminal's screen reader mode.
// The terminal's own output is read only in that mode.
import { createStore, useSelect, useStore } from "./store.ts";
import { useApp } from "./ctx.ts";
import { Announce } from "../controls/index.ts";
import { announcedText } from "../testing/tests.ts";

const said = createStore<{ text: string }>({ text: "" });
// The region is emptied for this long first, so the same words twice are read twice.
const clearMs = 100;
let pending: ReturnType<typeof setTimeout> | undefined;

/** Tells a screen reader text, from the region Announcer draws. */
export function announce(text: string): void {
  clearTimeout(pending);
  said.set({ text: "" });
  pending = setTimeout(() => said.set({ text }), clearMs);
}

/** The live regions for announce and for test runs starting and ending. Drawn once per window. */
export function Announcer() {
  const app = useApp();
  const { text } = useStore(said);
  const tests = useSelect(app.tests.store, (s) => announcedText(s.summary));
  return (
    <>
      <Announce text={text} />
      <Announce text={tests} />
    </>
  );
}
