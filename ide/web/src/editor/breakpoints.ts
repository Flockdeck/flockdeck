// Breakpoints in the editor: a dot in the gutter left of the line numbers,
// set and cleared by a click there or Ctrl+F8, on lines that move with edits;
// and a band across the line the program stopped on.
import { StateEffect, StateField } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { lineMarks } from "./linemarks.ts";

export const breakpoints = lineMarks({ gutterClass: "cm-breakpoints", markClass: "cm-breakpoint", title: "Breakpoint", text: "●", clickToggles: true });

/** Shows the program stopped at this line, counted from 1, or nowhere. */
export const setStopped = StateEffect.define<number | undefined>();

const band = Decoration.line({ class: "cm-stopped", attributes: { "aria-current": "step" } });

export const stoppedField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    for (const e of tr.effects) {
      if (!e.is(setStopped)) continue;
      const n = e.value;
      return n && n <= tr.state.doc.lines ? Decoration.set([band.range(tr.state.doc.line(n).from)]) : Decoration.none;
    }
    return deco.map(tr.changes);
  },
  provide: (f) => EditorView.decorations.from(f),
});
