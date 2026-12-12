// The phone's own Back, and the system's: a screen that opens adds an entry
// to the page's history, so the back gesture or button closes the screen
// instead of leaving the page. Back in the header takes the entry away again.
import type { Store } from "../../app/store.ts";
import type { Nav } from "./nav.ts";

/** The parts of a window's history this needs. */
export interface History {
  pushState(data: unknown, unused: string): void;
  back(): void;
}

/** Where popstate is heard. */
export interface PopTarget {
  addEventListener(type: "popstate", listener: () => void): void;
  removeEventListener(type: "popstate", listener: () => void): void;
}

/** Keeps one history entry while a screen is open. Returns what stops it. */
export function followBack(nav: Store<Nav>, history: History, page: PopTarget): () => void {
  let pushed = false;
  // A Back in the page takes its entry away, and the popstate that follows is that.
  let ours = 0;
  const changed = () => {
    const open = !!nav.get().screen;
    if (open && !pushed) {
      history.pushState({ flockdeckScreen: true }, "");
      pushed = true;
    } else if (!open && pushed) {
      pushed = false;
      ours++;
      history.back();
    }
  };
  const popped = () => {
    if (ours > 0) return void ours--;
    if (!pushed) return;
    pushed = false;
    nav.set({ screen: undefined });
  };
  const off = nav.subscribe(changed);
  page.addEventListener("popstate", popped);
  changed();
  return () => {
    off();
    page.removeEventListener("popstate", popped);
  };
}
