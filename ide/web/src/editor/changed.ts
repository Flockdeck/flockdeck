// Lines that differ from HEAD, marked as the mockup does. They move with edits
// until the next diff is read.
import { StateEffect, StateField } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { sideBySide } from "../changes/diff.ts";

/** The numbers of the lines on disk that a unified diff added or changed. */
export const changedLines = (diff: string): number[] => sideBySide(diff).flatMap((r) => (r.right?.changed ? [r.right.line] : []));

export const setChanged = StateEffect.define<readonly number[]>();

const mark = Decoration.line({ class: "cm-changed" });

export const changedField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(marks, tr) {
    for (const e of tr.effects) {
      if (e.is(setChanged)) return Decoration.set(e.value.filter((n) => n >= 1 && n <= tr.state.doc.lines).map((n) => mark.range(tr.state.doc.line(n).from)), true);
    }
    return marks.map(tr.changes);
  },
  provide: (f) => EditorView.decorations.from(f),
});
