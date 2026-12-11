// A file's text in an editable CodeMirror view, with its line endings kept.
// CodeMirror splits lines on any ending and, without a separator set, joins
// them with LF: a CRLF file read back with doc.toString() comes out changed,
// and saving that rewrites every line. So the separator is the file's own,
// and the text is always read and compared with sliceDoc, which uses it.
import { EditorState, type Annotation, type ChangeSpec, type Extension } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { eolOf } from "../app/text.ts";
import { lineDiff } from "./linediff.ts";

/** Splits and joins the view's lines with text's own line ending. */
export const keepEndings = (text: string): Extension => EditorState.lineSeparator.of(eolOf(text));

/** Tells onChange the whole text, as the file has it, after each change. */
export const onText = (onChange: (text: string) => void): Extension => EditorView.updateListener.of((u) => u.docChanged && onChange(u.state.sliceDoc()));

/** The extensions of an editable view of a buffer's text. */
export const bufferText = (text: string, onChange: (text: string) => void): Extension[] => [keepEndings(text), onText(onChange)];

/** Whether text uses another line ending than the view, which needs a new state for it. */
export const newEndings = (state: EditorState, text: string): boolean => state.facet(EditorState.lineSeparator) !== eolOf(text);

/**
 * Shows text from outside in view, unless it is already there. It is false,
 * and nothing is done, when the text's line ending is not the view's: the
 * caller makes a new state for it.
 */
export function syncText(view: EditorView, text: string, annotations?: Annotation<unknown>): boolean {
  if (view.state.sliceDoc() === text) return true;
  if (newEndings(view.state, text)) return false;
  view.dispatch({ changes: changesTo(view.state, text), ...(annotations && { annotations }) });
  return true;
}

/** Each line with the ending after it, the last without one. */
const withEndings = (lines: readonly string[], eol: string) => lines.map((l, i) => (i < lines.length - 1 ? l + eol : l));

/**
 * The changes that make state's text into text, line by line, so that the
 * caret, folds and marks on the lines that stay are kept. Past what the line
 * diff can take, the lines both share at the start and end are kept.
 */
export function changesTo(state: EditorState, text: string): ChangeSpec[] {
  const eol = state.facet(EditorState.lineSeparator) ?? "\n";
  const was = withEndings(state.doc.toJSON(), eol);
  const now = withEndings(text.split(eol), eol);
  // Where line i of the old text starts.
  const at = (i: number) => (i < was.length ? state.doc.line(i + 1).from : state.doc.length);
  const put = (from: number, to: number) => now.slice(from, to).join("");
  const lines = lineDiff(was, now);
  if (lines) return lines.map((c) => ({ from: at(c.fromA), to: at(c.toA), insert: put(c.fromB, c.toB) }));
  let head = 0;
  while (head < was.length && head < now.length && was[head] === now[head]) head++;
  let tail = 0;
  while (tail < was.length - head && tail < now.length - head && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  return [{ from: at(head), to: at(was.length - tail), insert: put(head, now.length - tail) }];
}
