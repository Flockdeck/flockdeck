// A long list draws only the rows in sight of its scroller, and spacers for
// the rest, so a folder of 20,000 files or a status of 10,000 changes costs
// what a screenful does. A short list is drawn whole, as before.
import type { ComponentChildren, RefObject } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

/** Lists shorter than this are drawn whole. */
export const windowFrom = 300;
// Rows drawn past each edge of the view, so that arrow keys and a quick
// scroll find rows there.
const overscan = 30;
// A row's height until one is measured.
const guessHeight = 28;
// Rows drawn before the scroller is measured: a tall screen's worth.
const firstRows = 60;

/** What a list can ask of its window. */
export interface WindowControl {
  /**
   * Scrolls row index into view, then calls then with it once it is drawn.
   * The row is the one at index when reveal was called, found by its key, so
   * rows added or removed before the draw do not give then another one.
   */
  reveal(index: number, then?: (row: HTMLElement) => void): void;
}

// How many drawn rows are measured for the height of all of them.
const sampled = 30;

/**
 * The height of a row, from the heights of some drawn ones: the most common,
 * the smaller when two are as common. A row that is not like the others, such
 * as an error under a folder or a name being typed with its error shown, is
 * not taken for all of them.
 */
export function rowHeightOf(heights: readonly number[]): number | undefined {
  const counts = new Map<number, number>();
  for (const h of heights) if (h > 0) counts.set(Math.round(h * 2) / 2, (counts.get(Math.round(h * 2) / 2) ?? 0) + 1);
  let best: number | undefined;
  for (const [h, n] of counts) if (best === undefined || n > counts.get(best)! || (n === counts.get(best) && h < best)) best = h;
  return best;
}

interface Range {
  from: number;
  to: number;
}

/** The rows to draw: those in [from, to), and keep, a row that has the focus. */
export function drawnRows(count: number, range: Range, keep: number | undefined): number[] {
  const rows: number[] = [];
  const from = Math.max(0, range.from);
  const to = Math.min(count, range.to);
  if (keep !== undefined && keep >= 0 && keep < count && keep < from) rows.push(keep);
  for (let i = from; i < to; i++) rows.push(i);
  if (keep !== undefined && keep >= 0 && keep < count && keep >= to) rows.push(keep);
  return rows;
}

/** The index of the row keyed key, looking first where it was last; -1 if it has gone. */
export function indexOf(count: number, keyOf: (index: number) => string, key: string, was: number): number {
  if (was >= 0 && was < count && keyOf(was) === key) return was;
  for (let i = 0; i < count; i++) if (keyOf(i) === key) return i;
  return -1;
}

/** Which rows a scroller of view px, scrolled down top px past the list's start, shows. */
export function rowsInView(count: number, top: number, view: number, rowHeight: number): Range {
  return {
    from: Math.max(0, Math.floor(top / rowHeight) - overscan),
    to: Math.min(count, Math.ceil((top + view) / rowHeight) + overscan),
  };
}

/**
 * count rows drawn by row, each keyed by keyOf, inside scroller. A list of
 * windowFrom rows or more draws those in sight; the row with the focus stays
 * drawn when scrolled away, so the keyboard keeps its place. Each drawn row
 * is wrapped in an element with data-row, its index.
 */
export function Windowed(p: {
  count: number;
  scroller: RefObject<HTMLElement | null>;
  row: (index: number) => ComponentChildren;
  keyOf: (index: number) => string;
  control?: { current: WindowControl | undefined };
}) {
  const long = p.count >= windowFrom;
  const start = useRef<HTMLDivElement>(null);
  // How far down the list the scroller is, and how much it shows: the rows
  // follow from it and the count, so a list that grows keeps its window.
  const [view, setView] = useState<{ top: number; height: number }>();
  // The row with the focus, by its key, so that rows added above it do not
  // move the focus to another row.
  const [keep, setKeep] = useState<string>();
  const keptAt = useRef(-1);
  const keyOf = useRef(p.keyOf);
  keyOf.current = p.keyOf;
  const height = useRef(guessHeight);
  const afterDraw = useRef<{ key: string; then: (row: HTMLElement) => void }>(undefined);
  // The drawn row whose key is key, if it is drawn.
  const drawnRow = (key: string) => {
    for (let el = start.current?.nextElementSibling; el; el = el.nextElementSibling) {
      const row = (el as HTMLElement).dataset.row;
      if (row !== undefined && keyOf.current(Number(row)) === key) return el as HTMLElement;
    }
    return undefined;
  };

  // Where the list starts in the scroller's content, and what of it is in view.
  const measure = () => {
    const box = p.scroller.current;
    const at = start.current;
    if (!box || !at) return undefined;
    const offset = at.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop;
    return { box, offset };
  };
  const update = () => {
    const m = measure();
    if (!m) return;
    const next = { top: m.box.scrollTop - m.offset, height: m.box.clientHeight };
    setView((was) => (was && was.top === next.top && was.height === next.height ? was : next));
  };

  useEffect(() => {
    if (!long) return;
    const box = p.scroller.current;
    if (!box) return;
    const keepRowOf = (el: Element | null) => {
      const row = el?.closest?.<HTMLElement>("[data-row]");
      if (row && start.current?.parentElement?.contains(row)) setKeep(keyOf.current(Number(row.dataset.row)));
    };
    const onFocus = (e: FocusEvent) => keepRowOf(e.target as Element);
    // A row focused while the list was short is kept too, once it grows long.
    keepRowOf(document.activeElement);
    box.addEventListener("scroll", update, { passive: true });
    box.addEventListener("focusin", onFocus);
    addEventListener("resize", update);
    // A panel resized with nothing else drawn again, such as by dragging
    // the edge of a tool window, shows more or fewer rows.
    const resized = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(update);
    resized?.observe(box);
    return () => {
      box.removeEventListener("scroll", update);
      box.removeEventListener("focusin", onFocus);
      removeEventListener("resize", update);
      resized?.disconnect();
    };
  }, [long, p.scroller.current]);

  // The rows drawn now give the height of all of them; the window follows it.
  // Measured for a short list too, so that one growing long draws the right
  // rows at once rather than a first screenful.
  useLayoutEffect(() => {
    const heights: number[] = [];
    for (let el = start.current?.nextElementSibling; el && heights.length < sampled; el = el.nextElementSibling) {
      if ((el as HTMLElement).dataset.row !== undefined) heights.push(el.getBoundingClientRect().height);
    }
    const h = rowHeightOf(heights);
    if (h !== undefined && Math.abs(h - height.current) > 0.5) height.current = h;
    update();
    const want = afterDraw.current;
    const row = want && drawnRow(want.key);
    if (want && row) {
      afterDraw.current = undefined;
      want.then(row);
    }
  });

  if (p.control) {
    p.control.current = {
      reveal(index, then) {
        const key = p.keyOf(index);
        const drawn = drawnRow(key);
        if (then && !drawn) afterDraw.current = { key, then };
        if (!long) {
          if (then && drawn) then(drawn);
          return;
        }
        const m = measure();
        if (m && m.box.clientHeight > 0) {
          const top = m.offset + index * height.current;
          if (top < m.box.scrollTop || top + height.current > m.box.scrollTop + m.box.clientHeight) m.box.scrollTop = top - m.box.clientHeight / 2;
        }
        setKeep(key);
        update();
        if (then && drawn) then(drawn);
      },
    };
  }

  // Until measured, a screenful or so; with no layout to go by, such as
  // before the page is shown, all of it.
  const range = !view ? { from: 0, to: firstRows } : view.height > 0 ? rowsInView(p.count, view.top, view.height, height.current) : { from: 0, to: p.count };
  // Short or long, each row is in the same wrapper, so a list growing past
  // windowFrom keeps the rows it has.
  const rows = long ? drawnRows(p.count, range, keep === undefined ? undefined : (keptAt.current = indexOf(p.count, p.keyOf, keep, keptAt.current))) : Array.from({ length: p.count }, (_, i) => i);
  const parts: ComponentChildren[] = [];
  let next = 0;
  for (const i of rows) {
    if (i > next) parts.push(<div key={`gap ${next}`} role="none" style={{ height: `${(i - next) * height.current}px` }} />);
    parts.push(
      <div key={p.keyOf(i)} role="none" data-row={i}>
        {p.row(i)}
      </div>,
    );
    next = i + 1;
  }
  if (next < p.count) parts.push(<div key="gap end" role="none" style={{ height: `${(p.count - next) * height.current}px` }} />);
  return (
    <>
      <div ref={start} role="none" />
      {parts}
    </>
  );
}
