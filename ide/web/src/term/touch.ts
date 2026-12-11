// Finger drags for a terminal on a phone. The terminal's box takes every touch
// from the browser (touch-action: none) and xterm 6 does nothing with a drag,
// so a drag scrolls here, or selects text when asked to.
import type { Terminal as Xterm } from "@xterm/xterm";

/** A finger has to move this far (px) before it counts as a drag, not a tap. */
const slop = 8;

/** The whole rows a finger has moved since `last`, and the y to count from next. */
export function dragRows(last: number, y: number, rowHeight: number): { rows: number; last: number } {
  const rows = Math.trunc((last - y) / rowHeight);
  return { rows, last: last - rows * rowHeight };
}

/** A character cell: its column, and its row in the whole buffer. */
export interface Cell {
  col: number;
  row: number;
}

const clamp = (n: number, max: number) => Math.min(Math.max(n, 0), max);

/** The cell under a point on the terminal's screen, which shows rows from viewportY down. */
export function cellAt(
  x: number,
  y: number,
  screen: { left: number; top: number; width: number },
  rowHeight: number,
  size: { cols: number; rows: number; viewportY: number },
): Cell {
  return {
    col: clamp(Math.floor(((x - screen.left) / screen.width) * size.cols), size.cols - 1),
    row: size.viewportY + clamp(Math.floor((y - screen.top) / rowHeight), size.rows - 1),
  };
}

/** The selection from one cell to another, both included, in either order: what xterm's select takes. */
export function span(a: Cell, b: Cell, cols: number): { column: number; row: number; length: number } {
  const at = (c: Cell) => c.row * cols + c.col;
  const [from, to] = at(a) <= at(b) ? [a, b] : [b, a];
  return { column: from.col, row: from.row, length: at(to) - at(from) + 1 };
}

/**
 * Scrolls the terminal by rows, up when negative. A program on the alternate
 * screen, or one reading the mouse, has no history here to move through and is
 * given the wheel, as a mouse would give it.
 */
function scrollRows(host: HTMLElement, term: Xterm, rows: number, x: number, y: number) {
  if (term.buffer.active.type !== "alternate" && term.modes.mouseTrackingMode === "none") {
    term.scrollLines(rows);
    return;
  }
  const screen = host.querySelector(".xterm-screen");
  if (!screen) return;
  for (let i = 0; i < Math.abs(rows); i++) {
    screen.dispatchEvent(
      new WheelEvent("wheel", { bubbles: true, cancelable: true, clientX: x, clientY: y, deltaMode: 1, deltaY: Math.sign(rows) }),
    );
  }
}

/**
 * Starts watching the host's touches, for as long as the host lives.
 * select(true) makes a drag select text instead of scrolling.
 */
export function watchTouch(host: HTMLElement, term: Xterm): { select(on: boolean): void } {
  let at: { x: number; y: number; last: number; lastX: number; moved: boolean; from?: Cell } | undefined;
  let selecting = false;
  const rowHeight = () => {
    const row = host.querySelector(".xterm-rows > div");
    return row?.getBoundingClientRect().height || term.options.fontSize! * (term.options.lineHeight ?? 1);
  };
  const cell = (x: number, y: number): Cell | undefined => {
    const screen = host.querySelector(".xterm-screen")?.getBoundingClientRect();
    if (!screen?.width) return undefined;
    return cellAt(x, y, screen, rowHeight(), { cols: term.cols, rows: term.rows, viewportY: term.buffer.active.viewportY });
  };
  const start = (e: TouchEvent) => {
    const t = e.touches[0];
    at = e.touches.length === 1 && t ? { x: t.clientX, y: t.clientY, last: t.clientY, lastX: t.clientX, moved: false } : undefined;
    if (at && selecting) at.from = cell(at.x, at.y);
  };
  const move = (e: TouchEvent) => {
    const t = e.touches[0];
    if (!at || !t || e.touches.length !== 1) return;
    if (!at.moved && Math.abs(t.clientY - at.y) < slop && Math.abs(t.clientX - at.x) < slop) return;
    at.moved = true;
    e.preventDefault();
    if (selecting) {
      const to = cell(t.clientX, t.clientY);
      if (!at.from || !to) return;
      const s = span(at.from, to, term.cols);
      term.select(s.column, s.row, s.length);
      return;
    }
    // Wider than the screen when another window sized it: a drag also moves sideways.
    host.scrollLeft += at.lastX - t.clientX;
    at.lastX = t.clientX;
    const d = dragRows(at.last, t.clientY, rowHeight());
    at.last = d.last;
    if (d.rows) scrollRows(host, term, d.rows, t.clientX, t.clientY);
  };
  const end = () => void (at = undefined);
  host.addEventListener("touchstart", start, { passive: true });
  host.addEventListener("touchmove", move, { passive: false });
  host.addEventListener("touchend", end);
  host.addEventListener("touchcancel", end);
  return { select: (on) => void (selecting = on) };
}
