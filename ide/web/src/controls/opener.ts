// What a dialog or menu gives the focus back to when it closes. Safari does
// not focus a button that is clicked, so the element that had the focus when
// it opened can be the page itself; the element last pressed stands in.
let pressed: HTMLElement | undefined;

if (typeof document !== "undefined") {
  document.addEventListener(
    "pointerdown",
    (e) => {
      const at = (e.target as Element | null)?.closest?.<HTMLElement>('button, a[href], input, select, textarea, [tabindex]');
      pressed = at && !(at as HTMLButtonElement).disabled ? at : undefined;
    },
    true,
  );
}

/** The element to give the focus back to, read as a dialog or menu opens. */
export function opener(): HTMLElement | undefined {
  const at = document.activeElement as HTMLElement | null;
  if (at && at !== document.body) return at;
  return pressed?.isConnected ? pressed : undefined;
}

/**
 * Whether el would act on a click: neither disabled nor aria-disabled. A
 * Button with a reason is aria-disabled, and keeps the focus a keyboard
 * gives it, but is not where the focus is put on the reader's behalf.
 */
export const usable = (el: Element): boolean => !el.matches(':disabled, [aria-disabled="true"]');

/** A button that acts on a click, as a selector. */
export const usableButton = 'button:not(:disabled):not([aria-disabled="true"])';

// :not(:disabled) is :enabled, in a form the test DOM also understands.
export const focusable = 'button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), a[href], [tabindex]:not([tabindex="-1"])';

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

/**
 * Once el has gone from the page, as when the reply to an action redraws the
 * view without it, gives the focus it dropped to the first of candidates that
 * can take it. Gives up after five seconds if el stays.
 */
export function refocusWhenGone(el: Element, ...candidates: Parameters<typeof refocus>): void {
  whenGone(el, () => refocus(...candidates));
}

/** Runs then once el has gone from the page. Gives up after five seconds if el stays. */
export function whenGone(el: Element, then: () => void): void {
  const stop = performance.now() + 5000;
  const look = () => {
    if (!el.isConnected) return then();
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  look();
}

/**
 * The controls next to el in the page's order, nearest first, after it and
 * then before it, leaving out those inside outside and those disabled: where
 * the focus goes when el is gone.
 */
export function beside(el: Element, outside?: Element | null): HTMLElement[] {
  const all = [...document.querySelectorAll<HTMLElement>(focusable)].filter((x) => !outside?.contains(x) && (x === el || usable(x)));
  const at = all.indexOf(el as HTMLElement);
  return at < 0 ? [] : [...all.slice(at + 1, at + 21), ...all.slice(Math.max(0, at - 20), at).reverse()];
}

/**
 * Call before taking away holder, the notice or row the focused control is
 * in, as its Dismiss or the Delete key does: once it is gone, the focus goes
 * to the nearest control left outside it, not to the page. With only, to the
 * nearest that matches it, as a list's next row.
 */
export function focusNearWhenGone(holder: Element | null | undefined, only?: string): void {
  const at = document.activeElement;
  if (!holder || !(at instanceof HTMLElement) || !holder.contains(at)) return;
  refocusWhenGone(holder, ...beside(at).filter((x) => !holder.contains(x) && (!only || x.matches(only))));
}
