// A terminal held in memory for the phone's controls (PhoneTerm), used by the tests.
import type { PhoneTerm } from "./Controls.tsx";

export class FakeTerm implements PhoneTerm {
  fontSize = 0;
  sized = 0;
  /** The lines on screen, top first. */
  lines: string[] = [];
  #parsed = new Set<() => void>();
  #scrolled = new Set<(y: number) => void>();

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
  };

  /** Moves the view to a line, as a drag on the screen does. */
  scrollTo(y: number): void {
    this.term.buffer.active.viewportY = y;
    this.#scrolled.forEach((l) => l(y));
  }

  takeSize(): void {
    this.sized++;
  }

  setFontSize(px: number): void {
    this.fontSize = px;
  }
}
