// The terminals this window holds, by host terminal id. Kept apart from the
// xterm.js code in terminals.ts, which loads only when a terminal first shows.
import type { Terminal as Xterm } from "@xterm/xterm";
import type { Controller } from "../app/controller.ts";

export interface Held {
  id: string;
  element: HTMLDivElement;
  term: Xterm;
  /** Shows the terminal in a container and returns what takes it out again. */
  mount(container: HTMLElement): () => void;
  find(query: string, back: boolean): void;
  /** On a touch screen, a drag selects text instead of scrolling while on. */
  selectByTouch(on: boolean): void;
  /** Changes the text size and, if this window sizes the PTY, its size. */
  setFontSize(px: number): void;
  /** Whether Ctrl and the wheel have changed this window's text size from the setting. */
  zoomed(): boolean;
  /** Puts the text size back to the setting. */
  resetZoom(): void;
  /** Makes this window the one that sizes the PTY, as typing in it does. */
  takeSize(): void;
  /** Called with whether another window sizes the PTY, at once and on each change. */
  onSizedElsewhere(listener: (elsewhere: boolean) => void): () => void;
  onMatches(listener: (index: number, count: number) => void): () => void;
  onError(listener: (message: string | undefined) => void): () => void;
  /** Called once the host has attached the terminal, at once if it has. */
  onReady(listener: () => void): () => void;
  /** Called once its process has ended and all its output is written, at once if it has. */
  onEnded(listener: () => void): () => void;
}

export interface Inner extends Held {
  /** Attaches again on a new connection, keeping the element and its focus. */
  reattach(): void;
  /** Whether it is in a view now. */
  shown(): boolean;
  dispose(): void;
}

/** What a find in a terminal says of its matches, nothing before a search: "2 of 5". */
/**
 * How many matches a find in a terminal has, and which is shown. Past its
 * limit the search counts no further, and gives no index. kept is how many
 * lines the terminal keeps to search back through.
 */
export const matchText = (query: string, count: [index: number, total: number] | undefined, kept: number): string =>
  !query || !count
    ? ""
    : count[1] === 0
      ? `No matches in the last ${kept.toLocaleString("en")} lines`
      : count[0] < 0
        ? `More than ${count[1].toLocaleString("en")} matches. Narrow the search.`
        : `${count[0] + 1} of ${count[1]}`;

export const all = new WeakMap<Controller, Map<string, Inner>>();

/** The terminal of this id if this window already holds it. Attaches nothing. */
export const heldTerminal = (app: Controller, id: string): Held | undefined => all.get(app)?.get(id);
