// Bookmarks in the editor: a mark in their own gutter, on lines that move with
// the edits made here.
import { lineMarks } from "./linemarks.ts";

const bookmarks = lineMarks({ gutterClass: "cm-bookmarks", markClass: "cm-bookmark", title: "Bookmark", text: "●" });

export { fromOutside } from "./linemarks.ts";
export const setBookmarks = bookmarks.set;
export const bookmarkField = bookmarks.field;
export const bookmarkLines = bookmarks.lines;
export const bookmarkGutter = bookmarks.extension;
