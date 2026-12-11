// Extend selection and its undo, as JetBrains editors have them: each press
// selects the next larger piece of code around the selection. The file's
// language server says what the pieces are when it can; otherwise the syntax
// tree does: the word, then what the brackets hold, then the brackets with
// it, and so on to the file.
import { EditorSelection, StateEffect, StateField, type EditorState, type SelectionRange } from "@codemirror/state";
import { syntaxTree } from "@codemirror/language";
import type { Command, EditorView } from "@codemirror/view";
import type { LSPRange } from "../../../proto/ts/proto.ts";
import { askerOf } from "./lsp/extension.ts";
import { offsetIn, posAt } from "./lsp/places.ts";

const opening = new Set(["(", "[", "{", "<"]);
const closing = new Set([")", "]", "}", ">"]);

/** The next larger piece of code around a range, or undefined at the whole text. */
export function grown(state: EditorState, r: SelectionRange): { from: number; to: number } | undefined {
  const bigger = (from: number, to: number) => from <= r.from && to >= r.to && (from < r.from || to > r.to);
  const word = r.empty ? state.wordAt(r.head) : null;
  if (word && bigger(word.from, word.to)) return word;
  for (let node: ReturnType<typeof syntaxTree>["topNode"] | null = syntaxTree(state).resolveInner(r.from, 1); node; node = node.parent) {
    const first = node.firstChild;
    const last = node.lastChild;
    // What the brackets hold comes before the brackets.
    if (first && last && first !== last && opening.has(state.sliceDoc(first.from, first.to)) && closing.has(state.sliceDoc(last.from, last.to))) {
      if (bigger(first.to, last.from)) return { from: first.to, to: last.from };
    }
    if (bigger(node.from, node.to)) return { from: node.from, to: node.to };
  }
  return bigger(0, state.doc.length) ? { from: 0, to: state.doc.length } : undefined;
}

const push = StateEffect.define<EditorSelection>();
const pop = StateEffect.define<null>();

/** The selections each extend came from, newest last, until the selection changes another way. */
export const growing = StateField.define<readonly EditorSelection[]>({
  create: () => [],
  update(stack, tr) {
    for (const e of tr.effects) {
      if (e.is(push)) return [...stack, e.value];
      if (e.is(pop)) return stack.slice(0, -1);
    }
    return tr.selection || tr.docChanged ? [] : stack;
  },
});

/** The first of a server's pieces, smallest first, larger than a range and holding it. */
export function grownBy(state: EditorState, r: SelectionRange, pieces: readonly LSPRange[]): { from: number; to: number } | undefined {
  for (const p of pieces) {
    const from = offsetIn(state.doc, p.start);
    const to = offsetIn(state.doc, p.end);
    if (from <= r.from && to >= r.to && (from < r.from || to > r.to)) return { from, to };
  }
  return undefined;
}

function select(view: EditorView, ranges: readonly SelectionRange[]): boolean {
  const { selection } = view.state;
  if (ranges.every((r, i) => r.eq(selection.ranges[i]!))) return false;
  view.dispatch({ selection: EditorSelection.create(ranges, selection.mainIndex), effects: push.of(selection), userEvent: "select" });
  return true;
}

/** Each selection grown by the syntax tree. */
const bySyntax = (view: EditorView) =>
  select(
    view,
    view.state.selection.ranges.map((r) => {
      const g = grown(view.state, r);
      return g ? EditorSelection.range(g.from, g.to) : r;
    }),
  );

/**
 * Selects the next larger piece of code around each selection. With one
 * selection and a language server, the server's pieces; when it has none,
 * or the text or selection changed while it was asked, the syntax tree's.
 */
export const extendSelection: Command = (view) => {
  const on = askerOf(view.state)();
  const { selection, doc } = view.state;
  if (!on || selection.ranges.length > 1) return bySyntax(view);
  const main = selection.main;
  void on.selectionRanges(posAt(doc, main.from)).then((pieces) => {
    if (view.state.selection !== selection || view.state.doc !== doc) return;
    const g = pieces && grownBy(view.state, main, pieces);
    if (g) select(view, [EditorSelection.range(g.from, g.to)]);
    else bySyntax(view);
  });
  return true;
};

/** Goes back to the selection before the last extend. */
export const shrinkSelection: Command = (view) => {
  const last = view.state.field(growing, false)?.at(-1);
  if (!last) return false;
  view.dispatch({ selection: last, effects: pop.of(null), userEvent: "select" });
  return true;
};
