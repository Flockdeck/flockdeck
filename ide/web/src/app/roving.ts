// One Tab stop for a tree or list: the arrow keys move between its items, and
// Tab leaves it. Coming back in lands on the item last used. Typing letters
// moves to the next item whose name starts with them.
import type { RefObject } from "preact";
import { useEffect, useRef } from "preact/hooks";

// Letters typed within this long are one name.
const typeAheadPause = 500;

/** What tells an item apart from the others across a redraw, and what it is called. */
const itemKey = (el: HTMLElement) => el.dataset.path ?? el.dataset.key ?? "";
const itemName = (el: HTMLElement) => (el.querySelector(".tree-name, .list-title") ?? el).textContent?.trim() ?? "";

/**
 * Gives one of box's items the Tab stop: the one used last if it is still
 * there, else the one marked current or selected, else the first.
 */
export function placeTabStop(box: HTMLElement, item: string, last: string | undefined): HTMLElement | undefined {
  const all = [...box.querySelectorAll<HTMLElement>(item)];
  // A disabled item cannot take the focus, so it cannot be the stop.
  const items = all.filter((el) => !el.matches(":disabled"));
  const stop =
    items.find((el) => el === document.activeElement) ??
    (last === undefined ? undefined : items.find((el) => itemKey(el) === last)) ??
    items.find((el) => ["aria-current", "aria-selected", "aria-pressed"].some((a) => el.getAttribute(a) === "true")) ??
    items[0];
  // Only rows whose stop changes are written: a folder of thousands of rows
  // places the stop again on every row added.
  for (const el of all) {
    const want = el === stop ? "0" : "-1";
    if (el.getAttribute("tabindex") !== want) el.setAttribute("tabindex", want);
  }
  return stop;
}

/**
 * The item after from whose name starts with typed, going round to the top.
 * A first letter looks past from; more letters may stay on it.
 */
export function typeAheadTarget(items: readonly HTMLElement[], from: HTMLElement | undefined, typed: string): HTMLElement | undefined {
  const start = from ? items.indexOf(from) : -1;
  const first = typed.length === 1 ? 1 : 0;
  for (let i = 0; i < items.length; i++) {
    const el = items[(start + first + i + items.length) % items.length]!;
    if (itemName(el).toLowerCase().startsWith(typed)) return el;
  }
  return undefined;
}

/**
 * Makes the items under box, found by the item selector, one Tab stop. The
 * items keep their own arrow keys; this adds the Tab stop and type-ahead.
 */
export function useRoving(box: RefObject<HTMLElement | null>, item: string): void {
  const last = useRef<string | undefined>(undefined);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const place = () => placeTabStop(el, item, last.current);
    place();
    // Rows come and go as folders open and lists load.
    const seen = new MutationObserver(place);
    seen.observe(el, { childList: true, subtree: true });
    const focused = (e: FocusEvent) => {
      const at = (e.target as HTMLElement).closest?.<HTMLElement>(item);
      if (!at || !el.contains(at)) return;
      last.current = itemKey(at);
      place();
    };
    let typed = "";
    let pause: ReturnType<typeof setTimeout> | undefined;
    const keyDown = (e: KeyboardEvent) => {
      const from = (e.target as HTMLElement).closest?.<HTMLElement>(item);
      if (!from || e.ctrlKey || e.metaKey || e.altKey || e.key.length !== 1) return;
      // Space chooses the item, unless it is part of a name being typed.
      if (e.key === " " && !typed) return;
      typed += e.key.toLowerCase();
      clearTimeout(pause);
      pause = setTimeout(() => (typed = ""), typeAheadPause);
      const to = typeAheadTarget([...el.querySelectorAll<HTMLElement>(item)].filter((x) => !x.matches(":disabled")), from, typed);
      e.preventDefault();
      to?.focus();
    };
    el.addEventListener("focusin", focused);
    el.addEventListener("keydown", keyDown);
    return () => {
      seen.disconnect();
      clearTimeout(pause);
      el.removeEventListener("focusin", focused);
      el.removeEventListener("keydown", keyDown);
    };
  }, [item]);
}
