// More than one caret: Alt+click adds one, Alt+Shift+drag or a middle drag
// selects a column, and the occurrence keys add and take away matches.
import { EditorSelection, EditorState, type Extension } from "@codemirror/state";
import { EditorView, rectangularSelection, type Command } from "@codemirror/view";
import { selectNextOccurrence, selectSelectionMatches } from "@codemirror/search";
import type { Selected } from "../app/controller.ts";

type Mouse = Pick<MouseEvent, "altKey" | "shiftKey" | "ctrlKey" | "metaKey" | "button">;

/**
 * The size of the selection, or nothing for a single caret with nothing
 * selected. Lines are counted for each range, so two carets on one line
 * count it twice, as the lines an edit there would touch.
 */
export function selectedOf(state: EditorState): Selected | undefined {
  const { ranges } = state.selection;
  let chars = 0;
  let lines = 0;
  for (const r of ranges) {
    chars += r.to - r.from;
    if (!r.empty) lines += state.doc.lineAt(r.to).number - state.doc.lineAt(r.from).number + 1;
  }
  return ranges.length > 1 || chars > 0 ? { chars, lines, carets: ranges.length } : undefined;
}

/** A click that adds a caret. Ctrl+click is go to definition. */
export const addsCaret = (e: Mouse) => e.button === 0 && e.altKey && !e.shiftKey;

/** A drag that selects a column. */
export const selectsColumn = (e: Mouse) => (e.button === 0 && e.altKey && e.shiftKey) || e.button === 1;

export const carets: Extension = [
  EditorState.allowMultipleSelections.of(true),
  EditorView.clickAddsSelectionRange.of(addsCaret),
  rectangularSelection({ eventFilter: selectsColumn }),
];

/** Selects the word at the caret, or adds the next occurrence of the selection. The one added is the main one. */
export const nextOccurrence: Command = (view) => {
  const before = view.state.selection;
  return selectNextOccurrence({
    state: view.state,
    dispatch: (tr) => {
      const ranges = tr.newSelection.ranges;
      const added = ranges.length === before.ranges.length + 1 ? ranges.findIndex((r) => !before.ranges.some((b) => b.eq(r))) : -1;
      view.dispatch(added < 0 ? tr : { selection: EditorSelection.create(ranges, added), effects: tr.effects, userEvent: "select" });
    },
  });
};

/** Takes the newest occurrence, the main range, out of the selection. */
export const dropOccurrence: Command = (view) => {
  const { ranges, mainIndex } = view.state.selection;
  if (ranges.length < 2) return false;
  const rest = ranges.filter((_, i) => i !== mainIndex);
  const main = Math.max(0, mainIndex - 1);
  view.dispatch({ selection: EditorSelection.create(rest, main), effects: EditorView.scrollIntoView(rest[main]!), userEvent: "select" });
  return true;
};

/** Selects every occurrence of the main selection, or of the word at the caret. */
export const allOccurrences: Command = (view) => {
  const { main } = view.state.selection;
  const word = main.empty ? view.state.wordAt(main.head) : main;
  if (!word) return false;
  const one = view.state.update({ selection: EditorSelection.single(word.from, word.to) }).state;
  return selectSelectionMatches({
    state: one,
    dispatch: (tr) => view.dispatch({ selection: tr.newSelection, userEvent: "select.search.matches" }),
  });
};
