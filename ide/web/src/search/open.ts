// Opens the command box, which loads its code only when it first shows, and
// what it starts with.
import type { Controller } from "../app/controller.ts";

/** Opens the command box at a line of the file on screen. */
export const goToLine = (app: Controller) => app.store.set({ command: { chip: "Everything", query: ":" } });

/** What Find in files starts with: the selected text, if it is on one line. */
export const findQuery = (selected: string): string | undefined => (selected && !/[\r\n]/.test(selected) ? selected : undefined);
