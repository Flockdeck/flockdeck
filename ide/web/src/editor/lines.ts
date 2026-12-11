// Duplicate, as JetBrains editors have it: the selection if there is one,
// otherwise the caret's line.
import { EditorSelection } from "@codemirror/state";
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
