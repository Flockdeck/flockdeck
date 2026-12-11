// Extend selection and its undo, as JetBrains editors have them: each press
// selects the next larger piece of code around the selection, the word, then
// what the brackets hold, then the brackets with it, and so on to the file.
import { EditorSelection, StateEffect, StateField, type EditorState, type SelectionRange } from "@codemirror/state";
import { syntaxTree } from "@codemirror/language";
import type { Command } from "@codemirror/view";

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

/** Selects the next larger piece of code around each selection. */
export const extendSelection: Command = (view) => {
  const { state } = view;
  const ranges = state.selection.ranges.map((r) => {
    const g = grown(state, r);
    return g ? EditorSelection.range(g.from, g.to) : r;
  });
  if (ranges.every((r, i) => r.eq(state.selection.ranges[i]!))) return false;
  view.dispatch({ selection: EditorSelection.create(ranges, state.selection.mainIndex), effects: push.of(state.selection), userEvent: "select" });
  return true;
};

/** Goes back to the selection before the last extend. */
export const shrinkSelection: Command = (view) => {
  const last = view.state.field(growing, false)?.at(-1);
  if (!last) return false;
  view.dispatch({ selection: last, effects: pop.of(null), userEvent: "select" });
  return true;
};
