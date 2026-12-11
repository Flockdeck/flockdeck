// A terminal held in memory for the phone's controls (PhoneTerm), used by the tests.
import type { PhoneTerm } from "./Controls.tsx";

export class FakeTerm implements PhoneTerm {
  fontSize = 0;
  sized = 0;
  /** The lines on screen, top first. */
  lines: string[] = [];
  #parsed = new Set<() => void>();
  #scrolled = new Set<(y: number) => void>();
  #matches = new Set<(index: number, count: number) => void>();
  #selected = new Set<() => void>();
  selection = "";
  /** Whether a drag selects, as selectByTouch last set it. */
  touchSelects = false;
  #found = -1;
  /** Each find asked for, as [query, back]. */
  finds: [string, boolean][] = [];

  term = {
    rows: 24,
    modes: { bracketedPasteMode: true, applicationCursorKeysMode: false },
    buffer: {
      active: {
        baseY: 0,
        viewportY: 0,
        getLine: (y: number) => {
          const text = this.lines[y];
          return text === undefined ? undefined : { isWrapped: false, translateToString: () => text };
        },
      },
    },
    onWriteParsed: (listener: () => void) => {
      this.#parsed.add(listener);
      return { dispose: () => void this.#parsed.delete(listener) };
    },
    onScroll: (listener: (y: number) => void) => {
      this.#scrolled.add(listener);
      return { dispose: () => void this.#scrolled.delete(listener) };
    },
    scrollToBottom: () => this.scrollTo(this.term.buffer.active.baseY),
    onSelectionChange: (listener: () => void) => {
      this.#selected.add(listener);
      return { dispose: () => void this.#selected.delete(listener) };
    },
    getSelection: () => this.selection,
  };

  /** Selects text, as a drag over it does. */
  select(text: string): void {
    this.selection = text;
    this.#selected.forEach((l) => l());
  }

  selectByTouch(on: boolean): void {
    this.touchSelects = on;
  }

  /** Moves the view to a line, as a drag on the screen does. */
  scrollTo(y: number): void {
    this.term.buffer.active.viewportY = y;
    this.#scrolled.forEach((l) => l(y));
  }

  /** Finds the lines holding the query, from the bottom up when back. */
  find(query: string, back: boolean): void {
    this.finds.push([query, back]);
    const count = query ? this.lines.filter((l) => l.includes(query)).length : 0;
    if (count === 0) this.#found = -1;
    else if (this.#found < 0) this.#found = back ? count - 1 : 0;
    else this.#found = (this.#found + (back ? count - 1 : 1)) % count;
    this.#matches.forEach((l) => l(this.#found, count));
  }

  onMatches(listener: (index: number, count: number) => void): () => void {
    this.#matches.add(listener);
    return () => void this.#matches.delete(listener);
  }

  takeSize(): void {
    this.sized++;
  }

  setFontSize(px: number): void {
    this.fontSize = px;
  }
}
