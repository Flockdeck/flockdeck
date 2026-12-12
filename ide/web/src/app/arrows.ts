/** Moves the focus from one item to the next for ArrowDown, or back for ArrowUp. Returns what it focused. */
export function arrowFocus(key: string, items: Iterable<HTMLElement>, from: EventTarget | null, wrap = false): HTMLElement | undefined {
  const step = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
  if (!step) return undefined;
  const list = [...items];
  const at = list.indexOf(from as HTMLElement) + step;
  const next = list[wrap ? (at + list.length) % list.length : at];
  next?.focus();
  return next;
}

/**
 * The keys of a menu's items: Up and Down move round them, Home and End go
 * to the first and last, and Esc and Tab close it. True if e was one of them.
 */
export function menuKey(e: KeyboardEvent, items: HTMLElement[], close: () => void): boolean {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") arrowFocus(e.key, items, document.activeElement, true);
  else if (e.key === "Home") items[0]?.focus();
  else if (e.key === "End") items.at(-1)?.focus();
  else if (e.key === "Escape" || e.key === "Tab") close();
  else return false;
  e.preventDefault();
  e.stopPropagation();
  return true;
}

export type TreeMove = "next" | "previous" | "first" | "last" | "expand" | "collapse" | "parent" | "rename" | "delete";

/** What a key does on a row of a tree, as in other trees. Enter opens, as a button does. */
export function treeKey(key: string, row: { dir: boolean; expanded: boolean }): TreeMove | undefined {
  switch (key) {
    case "ArrowDown":
      return "next";
    case "ArrowUp":
      return "previous";
    case "Home":
      return "first";
    case "End":
      return "last";
    case "ArrowRight":
      return !row.dir ? undefined : row.expanded ? "next" : "expand";
    case "ArrowLeft":
      return row.dir && row.expanded ? "collapse" : "parent";
    case "F2":
      return "rename";
    case "Delete":
      return "delete";
    default:
      return undefined;
  }
}

/** The items of box that can take the focus, in the order they are drawn. */
const focusable = (box: HTMLElement, item: string) => [...box.querySelectorAll<HTMLElement>(item)].filter((el) => !el.matches(":disabled"));

/** Up, Down, Home and End on an item of a list: they move the focus between box's items. */
export function listKeyDown(e: KeyboardEvent, box: HTMLElement | null, item: string): void {
  if (!box || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
  if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) return;
  e.preventDefault();
  const all = focusable(box, item);
  if (e.key === "Home") all[0]?.focus();
  else if (e.key === "End") all.at(-1)?.focus();
  else arrowFocus(e.key, all, e.currentTarget);
}

/**
 * The keys of an item of a tree drawn as nested lists, each item the first of
 * box's items in its list entry: Up, Down, Home and End move, Right opens or
 * goes in, and Left closes or goes to the item it is under.
 */
export function treeKeyDown(e: KeyboardEvent, box: HTMLElement | null, item: string, row: { parent: boolean; open: boolean; toggle: () => void }): void {
  if (!box || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
  const move = treeKey(e.key, { dir: row.parent, expanded: row.open });
  if (!move || move === "rename" || move === "delete") return;
  e.preventDefault();
  const from = e.currentTarget as HTMLElement;
  const all = focusable(box, item);
  if (move === "next" || move === "previous") arrowFocus(move === "next" ? "ArrowDown" : "ArrowUp", all, from);
  else if (move === "first") all[0]?.focus();
  else if (move === "last") all.at(-1)?.focus();
  else if (move === "expand" || move === "collapse") row.toggle();
  else {
    const up = from.closest("li")?.parentElement?.closest("li");
    if (up && box.contains(up)) up.querySelector<HTMLElement>(item)?.focus();
  }
}
