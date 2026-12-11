// Breakpoints in the editor: a dot in the gutter left of the line numbers,
// set and cleared by a click there or Ctrl+F8, on lines that move with edits;
// hollow where the debugger could not place one; and a band across the line
// the program stopped on.
import { RangeSet, StateEffect, StateField } from "@codemirror/state";
import {
  Decoration,
  EditorView,
  GutterMarker,
  gutterLineClass,
  type DecorationSet,
} from "@codemirror/view";
import { lineMarks } from "./linemarks.ts";

export const breakpoints = lineMarks({
  gutterClass: "cm-breakpoints",
  markClass: "cm-breakpoint",
  title: "Breakpoint",
  text: "●",
  clickToggles: true,
});

/** The breakpoint lines the debugger could not place, counted from 1. */
export const setUnplaced = StateEffect.define<readonly number[]>();

const unplacedLine = new (class extends GutterMarker {
  override elementClass = "cm-unplaced";
})();

/** Gives the gutter elements of each unplaced line a class, which shows its dot hollow. */
export const unplacedField = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(marks, tr) {
    for (const e of tr.effects) {
      if (!e.is(setUnplaced)) continue;
      const lines = [...new Set(e.value)]
        .filter((n) => n >= 1 && n <= tr.state.doc.lines)
        .sort((a, b) => a - b);
      return RangeSet.of(
        lines.map((n) => unplacedLine.range(tr.state.doc.line(n).from)),
      );
    }
    return marks.map(tr.changes);
  },
  provide: (f) => gutterLineClass.from(f),
});

/** Shows the program stopped at this line, counted from 1, or nowhere. */
export const setStopped = StateEffect.define<number | undefined>();

const band = Decoration.line({
  class: "cm-stopped",
  attributes: { "aria-current": "step" },
});

export const stoppedField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    for (const e of tr.effects) {
      if (!e.is(setStopped)) continue;
      const n = e.value;
      return n && n <= tr.state.doc.lines
        ? Decoration.set([band.range(tr.state.doc.line(n).from)])
        : Decoration.none;
    }
    return deco.map(tr.changes);
  },
  provide: (f) => EditorView.decorations.from(f),
});
