// Reformat code: the language server's edits, made in the editor as one
// change that one undo takes back, and left unsaved.
import { type EditorState } from "@codemirror/state";
import { indentUnit, getIndentUnit } from "@codemirror/language";
import type { Command } from "@codemirror/view";
import type { LSPRange } from "../../../../proto/ts/proto.ts";
import { askerOf } from "./extension.ts";
import { asFile, offsetIn, posAt } from "./places.ts";

/** The file's indent, as a server is told it. */
export function formatOptions(state: EditorState): { tabSize: number; insertSpaces: boolean } {
  const tabs = state.facet(indentUnit).includes("\t");
  return { tabSize: tabs ? state.tabSize : getIndentUnit(state), insertSpaces: !tabs };
}

/** Formats the selection, or the whole file when nothing is selected. */
export const formatCode: Command = (view) => {
  const on = askerOf(view.state)();
  if (!on || view.state.readOnly) return false;
  const doc = view.state.doc;
  const { from, to } = view.state.selection.main;
  const range: LSPRange | undefined = from === to ? undefined : { start: posAt(doc, from), end: posAt(doc, to) };
  void on.format(range, formatOptions(view.state)).then((edits) => {
    // Typed on while the server worked: its edits are for the text before.
    if (!edits?.length || view.state.doc !== doc) return;
    const changes = edits
      .map((e) => ({ from: offsetIn(doc, e.range.start), to: offsetIn(doc, e.range.end), insert: asFile(view.state, e.newText) }))
      .sort((a, b) => a.from - b.from);
    // Not "input.type": history would join it to the typing before.
    view.dispatch({ changes, userEvent: "input.format", scrollIntoView: true });
  });
  return true;
};
