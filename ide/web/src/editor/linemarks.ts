// Marks in a gutter of their own on lines that move with the edits made here,
// for bookmarks and breakpoints. A text replaced from outside, as when the
// file changed on disk, keeps them on their line numbers.
import { Annotation, RangeSet, StateEffect, StateField, type EditorState, type Extension, type StateEffectType } from "@codemirror/state";
import { GutterMarker, gutter, type EditorView } from "@codemirror/view";

/** Marks a change that replaces the text from outside the editor. */
export const fromOutside = Annotation.define<boolean>();

export interface LineMarks {
  /** Puts the marks on these lines, counted from 1. */
  set: StateEffectType<readonly number[]>;
  /** Adds or takes away the mark on a line. */
  toggle: StateEffectType<number>;
  field: StateField<RangeSet<GutterMarker>>;
  /** The marked lines of a state, in order, once each. */
  lines(state: EditorState): number[];
  /** Toggles the mark on the caret's line, where the marks are shown. */
  toggleAtCaret(view: EditorView): boolean;
  extension: Extension;
}

/** A kind of line mark: a gutter class, a mark's title and text, and whether a click in the gutter toggles one. */
export function lineMarks(o: { gutterClass: string; markClass: string; title: string; text: string; clickToggles?: boolean }): LineMarks {
  const set = StateEffect.define<readonly number[]>();
  const toggle = StateEffect.define<number>();
  class Mark extends GutterMarker {
    override toDOM() {
      const el = document.createElement("span");
      el.className = o.markClass;
      el.title = o.title;
      el.textContent = o.text;
      return el;
    }
  }
  const mark = new Mark();
  const place = (state: EditorState, lines: readonly number[]) =>
    RangeSet.of([...new Set(lines)].filter((n) => n >= 1 && n <= state.doc.lines).sort((a, b) => a - b).map((n) => mark.range(state.doc.line(n).from)));
  const linesIn = (state: EditorState, marks: RangeSet<GutterMarker>) => {
    const out: number[] = [];
    for (let it = marks.iter(); it.value; it.next()) {
      const n = state.doc.lineAt(it.from).number;
      if (out.at(-1) !== n) out.push(n);
    }
    return out;
  };
  const field = StateField.define<RangeSet<GutterMarker>>({
    create: () => RangeSet.empty,
    update(marks, tr) {
      for (const e of tr.effects) if (e.is(set)) return place(tr.state, e.value);
      let now = marks;
      if (tr.docChanged) now = tr.annotation(fromOutside) ? place(tr.state, linesIn(tr.startState, marks)) : marks.map(tr.changes);
      for (const e of tr.effects) {
        if (!e.is(toggle)) continue;
        const lines = linesIn(tr.state, now);
        now = place(tr.state, lines.includes(e.value) ? lines.filter((n) => n !== e.value) : [...lines, e.value]);
      }
      return now;
    },
  });
  const lines = (state: EditorState) => linesIn(state, state.field(field));
  const toggleAtCaret = (view: EditorView) => {
    if (!view.state.field(field, false)) return false;
    view.dispatch({ effects: toggle.of(view.state.doc.lineAt(view.state.selection.main.head).number) });
    return true;
  };
  const marks = gutter({
    class: o.gutterClass,
    markers: (v) => v.state.field(field),
    // A gutter that is clicked needs its width before it has a mark.
    ...(o.clickToggles && { initialSpacer: () => mark }),
    domEventHandlers: o.clickToggles
      ? {
          mousedown(view, block) {
            view.dispatch({ effects: toggle.of(view.state.doc.lineAt(block.from).number) });
            return true;
          },
        }
      : {},
  });
  return { set, toggle, field, lines, toggleAtCaret, extension: [field, marks] };
}
