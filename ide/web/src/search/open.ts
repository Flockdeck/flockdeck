// Opens the command box, which loads its code only when it first shows.
import type { Controller } from "../app/controller.ts";

/** Opens the command box at a line of the file on screen. */
export const goToLine = (app: Controller) => app.store.set({ command: { chip: "Everything", query: ":" } });
