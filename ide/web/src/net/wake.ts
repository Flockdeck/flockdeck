// A phone that sleeps, goes to the background or changes network leaves the
// reconnect timer waiting out a long back-off, or throttled. When the page is
// shown again or the network returns, it tries at once.

/** The parts of a window this needs. */
export interface Page {
  addEventListener(type: "online" | "pageshow", listener: () => void): void;
  removeEventListener(type: "online" | "pageshow", listener: () => void): void;
  document: {
    visibilityState: string;
    addEventListener(type: "visibilitychange", listener: () => void): void;
    removeEventListener(type: "visibilitychange", listener: () => void): void;
  };
}

/** Calls retry when the page comes back. Returns what stops it. */
export function retryOnReturn(page: Page, retry: () => void): () => void {
  const shown = () => {
    if (page.document.visibilityState === "visible") retry();
  };
  page.addEventListener("online", retry);
  page.addEventListener("pageshow", retry);
  page.document.addEventListener("visibilitychange", shown);
  return () => {
    page.removeEventListener("online", retry);
    page.removeEventListener("pageshow", retry);
    page.document.removeEventListener("visibilitychange", shown);
  };
}
