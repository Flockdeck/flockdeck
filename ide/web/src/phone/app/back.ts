// The phone's own Back, and the system's. A screen that opens adds an entry to
// the page's history, so the back gesture or button closes the screen instead
// of leaving the page; Back in the page takes the entry away again. Entries
// nest: a machine opened from the remote list holds one, and a session's
// screen inside it one more. Each entry carries its depth, so a popstate
// closes only the screens above the entry it lands on.
import type { Store } from "../../app/store.ts";
import type { Nav } from "./nav.ts";

/** The parts of a window's history this needs. */
export interface History {
  readonly state: unknown;
  pushState(data: unknown, unused: string): void;
  go(delta: number): void;
}

/** Where popstate is heard. */
export interface PopTarget {
  addEventListener(type: "popstate", listener: () => void): void;
  removeEventListener(type: "popstate", listener: () => void): void;
}

/** How many screens deep the current history entry is. */
const depthOf = (history: History) => {
  const d = (history.state as { flockdeckDepth?: unknown } | null)?.flockdeckDepth;
  return typeof d === "number" ? d : 0;
};

/** One screen's entry. set says whether the screen is open; close is called when the system's back closes it. */
export interface BackEntry {
  set(open: boolean): void;
  stop(): void;
}

export function backEntry(history: History, page: PopTarget, close: () => void): BackEntry {
  // The depth of the entry held, or 0 for none.
  let held = 0;
  const popped = () => {
    if (held === 0 || depthOf(history) >= held) return;
    held = 0;
    close();
  };
  page.addEventListener("popstate", popped);
  return {
    set(open) {
      if (open && held === 0) {
        held = depthOf(history) + 1;
        history.pushState({ flockdeckDepth: held }, "");
      } else if (!open && held > 0) {
        // Any entries above this one go with it, as their screens do.
        const n = depthOf(history) - held + 1;
        held = 0;
        if (n > 0) history.go(-n);
      }
    },
    stop() {
      page.removeEventListener("popstate", popped);
      held = 0;
    },
  };
}

/** Keeps one entry while a phone screen is open. Returns what stops it. */
export function followBack(nav: Store<Nav>, history: History, page: PopTarget): () => void {
  const entry = backEntry(history, page, () => nav.set({ screen: undefined }));
  const changed = () => entry.set(!!nav.get().screen);
  const off = nav.subscribe(changed);
  changed();
  return () => {
    off();
    entry.stop();
  };
}
