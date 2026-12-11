// Bookmarks in the editor: a mark in their own gutter, on lines that move with
// the edits made here. A bookmark with a mnemonic shows it in place of the dot.
import { StateEffect, StateField } from "@codemirror/state";
import { lineMarks } from "./linemarks.ts";

/** Each bookmarked line's mnemonic, by line number. */
export const setBookmarkNames = StateEffect.define<ReadonlyMap<number, string>>();

const names = StateField.define<ReadonlyMap<number, string>>({
  create: () => new Map(),
  update(held, tr) {
    for (const e of tr.effects) if (e.is(setBookmarkNames)) return e.value;
    return held;
  },
});

const bookmarks = lineMarks({
  gutterClass: "cm-bookmarks",
  markClass: "cm-bookmark",
  title: "Bookmark",
  text: "●",
  look: (state, from) => {
    const m = state.field(names, false)?.get(state.doc.lineAt(from).number);
    return m ? { text: m, title: `Bookmark ${m}` } : undefined;
  },
});

export { fromOutside } from "./linemarks.ts";
export const setBookmarks = bookmarks.set;
export const bookmarkField = bookmarks.field;
export const bookmarkLines = bookmarks.lines;
export const bookmarkGutter = [names, bookmarks.extension];
