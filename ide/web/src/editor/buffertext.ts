// A file's text in an editable CodeMirror view, with its line endings kept.
// CodeMirror splits lines on any ending and, without a separator set, joins
// them with LF: a CRLF file read back with doc.toString() comes out changed,
// and saving that rewrites every line. So the separator is the file's own,
// and the text is always read and compared with sliceDoc, which uses it.
import { EditorState, type Annotation, type Extension } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { eolOf } from "../app/text.ts";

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
  view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: view.state.toText(text) }, ...(annotations && { annotations }) });
  return true;
}
