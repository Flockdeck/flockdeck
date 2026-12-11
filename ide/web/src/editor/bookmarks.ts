// Bookmarks in the editor: a mark in their own gutter, on lines that move with
// the edits made here. A text replaced from outside, as when the file changed
// on disk, keeps them on their line numbers.
import { Annotation, RangeSet, StateEffect, StateField, type EditorState } from "@codemirror/state";
import { GutterMarker, gutter } from "@codemirror/view";

/** Puts the bookmarks on these lines, counted from 1. */
export const setBookmarks = StateEffect.define<readonly number[]>();

/** Marks a change that replaces the text from outside the editor. */
export const fromOutside = Annotation.define<boolean>();

class Mark extends GutterMarker {
  override toDOM() {
    const el = document.createElement("span");
    el.className = "cm-bookmark";
    el.title = "Bookmark";
    el.textContent = "●";
    return el;
  }
}
const mark = new Mark();

const place = (state: EditorState, lines: readonly number[]) =>
  RangeSet.of(
    [...new Set(lines)].filter((n) => n >= 1 && n <= state.doc.lines).sort((a, b) => a - b).map((n) => mark.range(state.doc.line(n).from)),
  );

/** The bookmarked lines of a state, in order, once each. */
export function bookmarkLines(state: EditorState): number[] {
  const out: number[] = [];
  for (let it = state.field(bookmarkField).iter(); it.value; it.next()) {
    const n = state.doc.lineAt(it.from).number;
    if (out.at(-1) !== n) out.push(n);
  }
  return out;
}

export const bookmarkField = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(marks, tr) {
    for (const e of tr.effects) if (e.is(setBookmarks)) return place(tr.state, e.value);
    if (!tr.docChanged) return marks;
    if (tr.annotation(fromOutside)) return place(tr.state, bookmarkLines(tr.startState));
    return marks.map(tr.changes);
  },
});

export const bookmarkGutter = [bookmarkField, gutter({ class: "cm-bookmarks", markers: (v) => v.state.field(bookmarkField) })];
