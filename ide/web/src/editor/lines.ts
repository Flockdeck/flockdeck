// Whole lines: Duplicate, as JetBrains editors have it, of the selection if
// there is one, otherwise the caret's line; and the lines a selection covers.
import { EditorSelection, type EditorState } from "@codemirror/state";
import { copyLineDown } from "@codemirror/commands";
import type { Command } from "@codemirror/view";

/** Puts a copy of each selection after it, or of each caret's line below it. */
export const duplicate: Command = (view) => {
  const { state } = view;
  if (state.readOnly) return false;
  if (state.selection.ranges.every((r) => r.empty)) return copyLineDown(view);
  const tr = state.changeByRange((r) => {
    if (r.empty) return { range: r };
    const text = state.sliceDoc(r.from, r.to);
    // The copy is selected, so another press copies again after it.
    return { changes: { from: r.to, insert: text }, range: EditorSelection.range(r.to, r.to + text.length) };
  });
  view.dispatch(state.update(tr, { scrollIntoView: true, userEvent: "input.copyline" }));
  return true;
};

/**
 * The lines the main selection covers, from 1. A selection that ends at the
 * start of a line, as one of whole lines does, leaves that line out.
 */
export function selectedLines(state: EditorState): { start: number; end: number } {
  const { from, to } = state.selection.main;
  const start = state.doc.lineAt(from).number;
  const last = state.doc.lineAt(to);
  return { start, end: to > from && last.from === to ? Math.max(start, last.number - 1) : last.number };
}
