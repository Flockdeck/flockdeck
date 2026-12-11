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
 * The index after start whose name starts with typed, going round to the top.
 * A first letter looks past start; more letters may stay on it. A start of -1
 * searches from the top.
 */
export function typeAheadIndex(count: number, name: (index: number) => string, start: number, typed: string): number | undefined {
  const first = typed.length === 1 ? 1 : 0;
  for (let i = 0; i < count; i++) {
    const at = (start + first + i + count) % count;
    if (name(at).toLowerCase().startsWith(typed)) return at;
  }
  return undefined;
}

/** typeAheadIndex over the items drawn in the page. */
export function typeAheadTarget(items: readonly HTMLElement[], from: HTMLElement | undefined, typed: string): HTMLElement | undefined {
  const at = typeAheadIndex(items.length, (i) => itemName(items[i]!), from ? items.indexOf(from) : -1, typed);
  return at === undefined ? undefined : items[at];
}

/**
 * A list that draws only some of its rows: type-ahead searches all of them
 * by this, not only those in the page.
 */
export interface AllRows {
  count: number;
  name(index: number): string;
  /** The row el is, or -1 if it is not one of them. */
  indexOf(el: HTMLElement): number;
  /** Brings row index into the page and focuses it. */
  go(index: number): void;
}

/**
 * Typing letters on an item moves to the next item whose name starts with
 * them; letters typed close together are one name.
 */
export class TypeAhead {
  #typed = "";
  #pause: ReturnType<typeof setTimeout> | undefined;

  /**
   * Handles e, a key pressed in box, whose items the item selector finds.
   * With all, the search covers every row of the list, drawn or not.
   */
  key(e: KeyboardEvent, box: HTMLElement, item: string, all?: AllRows): void {
    const from = (e.target as HTMLElement).closest?.<HTMLElement>(item);
    if (!from || !box.contains(from) || e.ctrlKey || e.metaKey || e.altKey || e.key.length !== 1) return;
    // Space chooses the item, unless it is part of a name being typed.
    if (e.key === " " && !this.#typed) return;
    this.#typed += e.key.toLowerCase();
    this.stop();
    this.#pause = setTimeout(() => (this.#typed = ""), typeAheadPause);
    e.preventDefault();
    const to = all && typeAheadIndex(all.count, all.name, all.indexOf(from), this.#typed);
    if (all && to !== undefined) return all.go(to);
    // Items outside the list, such as a tree's project rows, are found in the page.
    typeAheadTarget([...box.querySelectorAll<HTMLElement>(item)].filter((x) => !x.matches(":disabled")), from, this.#typed)?.focus();
  }

  /** Forgets the pause timer, as the list goes. */
  stop(): void {
    clearTimeout(this.#pause);
  }
}

/**
 * Makes the items under box, found by the item selector, one Tab stop. The
 * items keep their own arrow keys; this adds the Tab stop and type-ahead,
 * over all, when given, rather than the items drawn.
 */
export function useRoving(box: RefObject<HTMLElement | null>, item: string, all?: { current: AllRows | undefined }): void {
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
    const typing = new TypeAhead();
    const keyDown = (e: KeyboardEvent) => typing.key(e, el, item, all?.current);
    el.addEventListener("focusin", focused);
    el.addEventListener("keydown", keyDown);
    return () => {
      seen.disconnect();
      typing.stop();
      el.removeEventListener("focusin", focused);
      el.removeEventListener("keydown", keyDown);
    };
  }, [item]);
}
