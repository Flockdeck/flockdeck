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
