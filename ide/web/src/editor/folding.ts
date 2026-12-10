// Folding the block the caret is in, as JetBrains editors do, rather than
// only a block that starts on the caret's line.
import { foldEffect, foldable } from "@codemirror/language";
import type { Command } from "@codemirror/view";

// How far up a block's first line is looked for.
const reach = 2000;

/** Folds the innermost block that holds the caret. */
export const foldEnclosing: Command = (view) => {
  const { state } = view;
  const head = state.selection.main.head;
  const first = state.doc.lineAt(head).number;
  for (let n = first; n >= Math.max(1, first - reach); n--) {
    const line = state.doc.line(n);
    const range = foldable(state, line.from, line.to);
    if (!range || range.to < head || (n !== first && range.from > head)) continue;
    view.dispatch({ effects: foldEffect.of(range) });
    return true;
  }
  return false;
};
