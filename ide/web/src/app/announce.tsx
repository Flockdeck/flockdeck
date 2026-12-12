// Words a screen reader is told about things that happen out of view, such as
// a run or a test run ending, whatever the terminal's screen reader mode.
// The terminal's own output is read only in that mode.
import { createStore, useStore } from "./store.ts";
import { Announce } from "../controls/index.ts";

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

/** The live region for announce. Drawn once per window. */
export function Announcer() {
  return <Announce text={useStore(said).text} />;
}
