// Finger-drag scrolling for a terminal on a phone. The terminal's box takes
// every touch from the browser (touch-action: none) and xterm 6 does nothing
// with a drag, so a drag scrolls here.
import type { Terminal as Xterm } from "@xterm/xterm";

/** A finger has to move this far (px) before it counts as a drag, not a tap. */
const slop = 8;

/** The whole rows a finger has moved since `last`, and the y to count from next. */
export function dragRows(last: number, y: number, rowHeight: number): { rows: number; last: number } {
  const rows = Math.trunc((last - y) / rowHeight);
  return { rows, last: last - rows * rowHeight };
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

/** Starts watching the host's touches and returns what stops it. */
export function watchTouch(host: HTMLElement, term: Xterm): () => void {
  let at: { x: number; y: number; last: number; lastX: number; moved: boolean } | undefined;
  const rowHeight = () => {
    const row = host.querySelector(".xterm-rows > div");
    return row?.getBoundingClientRect().height || term.options.fontSize! * (term.options.lineHeight ?? 1);
  };
  const start = (e: TouchEvent) => {
    const t = e.touches[0];
    at = e.touches.length === 1 && t ? { x: t.clientX, y: t.clientY, last: t.clientY, lastX: t.clientX, moved: false } : undefined;
  };
  const move = (e: TouchEvent) => {
    const t = e.touches[0];
    if (!at || !t || e.touches.length !== 1) return;
    if (!at.moved && Math.abs(t.clientY - at.y) < slop && Math.abs(t.clientX - at.x) < slop) return;
    at.moved = true;
    e.preventDefault();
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
  return () => {
    host.removeEventListener("touchstart", start);
    host.removeEventListener("touchmove", move);
    host.removeEventListener("touchend", end);
    host.removeEventListener("touchcancel", end);
  };
}
