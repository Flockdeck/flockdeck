// Marks in a gutter of their own on lines that move with the edits made here,
// for bookmarks and breakpoints. A text replaced from outside, as when the
// file changed on disk, moves them with lines that stay and keeps them on
// their line numbers where lines were rewritten.
import { Annotation, MapMode, RangeSet, StateEffect, StateField, type EditorState, type Extension, type StateEffectType, type Transaction } from "@codemirror/state";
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

/** How one mark differs from the kind's: a class added, its own title, its own text. */
export interface Look {
  className?: string | undefined;
  title?: string | undefined;
  text?: string | undefined;
}

/**
 * A kind of line mark: a gutter class, a mark's title and text, whether a
 * click in the gutter toggles one, how a mark at a place looks, and what a
 * right-click on a line of the gutter does.
 */
export function lineMarks(o: {
  gutterClass: string;
  markClass: string;
  title: string;
  text: string;
  clickToggles?: boolean;
  look?: (state: EditorState, from: number) => Look | undefined;
  onContextMenu?: (view: EditorView, line: number) => void;
}): LineMarks {
  const set = StateEffect.define<readonly number[]>();
  const toggle = StateEffect.define<number>();
  class Mark extends GutterMarker {
    constructor(readonly look: Look = {}) {
      super();
    }
    override eq(other: Mark) {
      return other.look.className === this.look.className && other.look.title === this.look.title && other.look.text === this.look.text;
    }
    override toDOM() {
      const el = document.createElement("span");
      el.className = this.look.className ? `${o.markClass} ${this.look.className}` : o.markClass;
      el.title = this.look.title ?? o.title;
      el.textContent = this.look.text ?? o.text;
      return el;
    }
  }
  const mark = new Mark();
  // Each mark as it looks now, when marks can differ.
  const looked = (state: EditorState) => {
    const marks = state.field(field);
    if (!o.look) return marks;
    const out = [];
    for (let it = marks.iter(); it.value; it.next()) {
      const look = o.look(state, it.from);
      out.push((look ? new Mark(look) : mark).range(it.from));
    }
    return RangeSet.of(out);
  };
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
  // A text from outside moves a mark with its line when the line stays, and
  // keeps its number when the line was rewritten, as a reload does.
  const outsideLines = (tr: Transaction, lines: readonly number[]) =>
    lines.map((n) => {
      const to = tr.changes.mapPos(tr.startState.doc.line(n).from, 1, MapMode.TrackAfter);
      return to === null ? n : tr.state.doc.lineAt(to).number;
    });
  const field = StateField.define<RangeSet<GutterMarker>>({
    create: () => RangeSet.empty,
    update(marks, tr) {
      for (const e of tr.effects) if (e.is(set)) return place(tr.state, e.value);
      let now = marks;
      if (tr.docChanged) now = tr.annotation(fromOutside) ? place(tr.state, outsideLines(tr, linesIn(tr.startState, marks))) : marks.map(tr.changes);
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
    markers: (v) => looked(v.state),
    // A gutter that is clicked needs its width before it has a mark.
    ...(o.clickToggles && { initialSpacer: () => mark }),
    domEventHandlers: o.clickToggles
      ? {
          mousedown(view, block, e) {
            if ((e as MouseEvent).button !== 0) return false;
            view.dispatch({ effects: toggle.of(view.state.doc.lineAt(block.from).number) });
            return true;
          },
          contextmenu(view, block, e) {
            if (!o.onContextMenu) return false;
            // The gutter's own menu, not the editor's.
            e.preventDefault();
            e.stopPropagation();
            o.onContextMenu(view, view.state.doc.lineAt(block.from).number);
            return true;
          },
        }
      : {},
  });
  return { set, toggle, field, lines, toggleAtCaret, extension: [field, marks] };
}
