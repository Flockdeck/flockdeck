// What a screen reader is told of things that happen out of view, kept apart
// from the region that says it (announce.tsx), so that the controller can
// tell it without bringing the controls into the entry.
import { createStore } from "./store.ts";

export const said = createStore<{ text: string }>({ text: "" });
// The region is emptied for this long first, so the same words twice are read twice.
const clearMs = 100;
let pending: ReturnType<typeof setTimeout> | undefined;

/** Tells a screen reader text, from the region Announcer draws. */
export function announce(text: string): void {
  clearTimeout(pending);
  said.set({ text: "" });
  pending = setTimeout(() => said.set({ text }), clearMs);
}
