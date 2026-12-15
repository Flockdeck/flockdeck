// A window out of sight for a while, a background tab or a phone with its
// screen off, does less: what it does not show wakes it for nothing and
// drains a phone's battery. A quick switch away and back changes nothing.
import type { ShownPage } from "./reads.ts";

/** How long a page is hidden before it goes quiet. */
export const quietAfter = 10_000;

/**
 * Calls quiet once page has been hidden for quietAfter ms, and loud when it
 * is shown again after quiet. Returns what stops it.
 */
export function whileHidden(page: ShownPage, on: { quiet(): void; loud(): void }): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let quiet = false;
  const changed = () => {
    clearTimeout(timer);
    if (page.visibilityState === "hidden") {
      if (!quiet) timer = setTimeout(() => ((quiet = true), on.quiet()), quietAfter);
    } else if (quiet) {
      quiet = false;
      on.loud();
    }
  };
  page.addEventListener("visibilitychange", changed);
  changed();
  return () => {
    clearTimeout(timer);
    page.removeEventListener("visibilitychange", changed);
  };
}
