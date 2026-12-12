// The clipboard's text of each comparison with it, by its tab's id. It is
// read when the comparison is asked for, since a page may read the clipboard
// only then, and is kept only while the window is open.
const clipboards = new Map<string, string>();

/** Keeps the clipboard's text for the comparison tab with id. */
export const keepClipboard = (id: string, text: string): void => void clipboards.set(id, text);

/** Lets go of the clipboard's text of the comparison tab with id, when it closes. */
export const dropClipboard = (id: string): void => void clipboards.delete(id);

/** The clipboard's text kept for the comparison tab with id. */
export const clipboardOf = (id: string): string | undefined => clipboards.get(id);
