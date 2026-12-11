// Breakpoints in the editor: a dot in the gutter left of the line numbers,
// set and cleared by a click there or Ctrl+F8, on lines that move with edits.
// A dot looks as its breakpoint is: with a condition, a logpoint, or hollow
// where the debugger did not take it, with the reason as its title. A
// right-click on the gutter edits the line's breakpoint. A band runs across
// the line the program stopped on.
import { Facet, RangeSet, RangeValue, StateEffect, StateField, type EditorState } from "@codemirror/state";
import { Decoration, EditorView, type DecorationSet } from "@codemirror/view";
import { lineMarks, type Look } from "./linemarks.ts";

/** How each line's dot looks, where it differs from a plain one, by line counted from 1. */
export const setLooks = StateEffect.define<readonly { line: number; look: Look }[]>();

class LookValue extends RangeValue {
  constructor(readonly look: Look) {
    super();
  }
}

const looksField = StateField.define<RangeSet<LookValue>>({
  create: () => RangeSet.empty,
  update(looks, tr) {
    for (const e of tr.effects) {
      if (!e.is(setLooks)) continue;
      const doc = tr.state.doc;
      const placed = e.value.filter((x) => x.line >= 1 && x.line <= doc.lines).sort((a, b) => a.line - b.line);
      return RangeSet.of(placed.map((x) => new LookValue(x.look).range(doc.line(x.line).from)));
    }
    return looks.map(tr.changes);
  },
});

const lookAt = (state: EditorState, from: number): Look | undefined => {
  let found: Look | undefined;
  state.field(looksField, false)?.between(from, from, (start, _, v) => {
    if (start === from) found = v.look;
  });
  return found;
};

/** What a right-click on a line of the breakpoint gutter does. */
export const breakpointMenu = Facet.define<(line: number) => void, ((line: number) => void) | undefined>({ combine: (v) => v[0] });

export const breakpoints = lineMarks({
  gutterClass: "cm-breakpoints",
  markClass: "cm-breakpoint",
  title: "Breakpoint",
  text: "●",
  clickToggles: true,
  look: lookAt,
  onContextMenu: (view, line) => view.state.facet(breakpointMenu)?.(line),
});

/** The breakpoint gutter with its looks; the right-click goes to menu. */
export const breakpointGutter = (menu: (line: number) => void) => [looksField, breakpoints.extension, breakpointMenu.of(menu)];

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
