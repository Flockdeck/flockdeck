// Tests that read the syntax tree, as folds, sticky lines, breadcrumbs,
// extend selection and indentation do, parse the whole document first. The
// parser stops when its time is up, which a run under load reaches before
// the end of even a short document, and the tree is then cut short.
import { ensureSyntaxTree, forceParsing } from "@codemirror/language";
import type { EditorState } from "@codemirror/state";
import type { EditorView } from "@codemirror/view";

const budget = 5000;

/**
 * state, with its whole document parsed. ensureSyntaxTree parses on, but
 * syntaxTree(state) keeps the tree the state was made with; the state after
 * an empty update holds the whole one, as forceParsing's dispatch does for a
 * view.
 */
export function parsed(state: EditorState): EditorState {
  ensureSyntaxTree(state, state.doc.length, budget);
  return state.update({}).state;
}

/** view, with its whole document parsed and the tree in its state. */
export function parsedView<T extends EditorView>(view: T): T {
  forceParsing(view, view.state.doc.length, budget);
  return view;
}
