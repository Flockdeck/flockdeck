// Where the focus goes once the control that had it is gone. Apart from
// opener.ts, whose other helpers the phone's first load has no use for.

/**
 * After the control in use has gone from the page or been disabled, which drops
 * the focus on the body, gives it to the first of these that can take it. Waits
 * a frame, so that the page has been redrawn. A function is asked then, for an
 * element the redraw made.
 */
export function refocus(...candidates: (HTMLElement | string | (() => HTMLElement | null | undefined) | null | undefined)[]): void {
  requestAnimationFrame(() => {
    // A button just disabled can still be the active element in this frame.
    const at = document.activeElement;
    if (at && at !== document.body && !at.matches(":disabled")) return;
    for (const c of candidates) {
      const el = typeof c === "string" ? document.querySelector<HTMLElement>(c) : typeof c === "function" ? c() : c;
      if (!el?.isConnected || el === document.body || el.matches(":disabled")) continue;
      return el.focus();
    }
  });
}
