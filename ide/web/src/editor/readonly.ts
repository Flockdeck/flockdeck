// What every plain view of a file's text has: line numbers, its syntax, the
// editor's look and a name for screen readers. Most are read only.
import { EditorState, type Extension } from "@codemirror/state";
import { EditorView, keymap, lineNumbers } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { bufferText } from "./buffertext.ts";
import { look } from "./CodeEditor.tsx";
import { loadSyntax, syntax, syntaxOf } from "./syntax.ts";

const shown = (path: string, name: string, wrap: boolean): Extension[] => [
  lineNumbers(),
  wrap ? EditorView.lineWrapping : [],
  syntaxOf(path),
  look,
  EditorView.contentAttributes.of({ "aria-label": name }),
];

export const readOnlyText = (path: string, name: string, wrap = false): Extension[] => [...shown(path, name, wrap), EditorState.readOnly.of(true)];

/** The same view of a buffer's text, to be changed, with undo; onChange is told each change. */
export const editableText = (path: string, name: string, text: string, onChange: (text: string) => void, wrap = false): Extension[] => [
  ...shown(path, name, wrap),
  bufferText(text, onChange),
  history(),
  keymap.of([...defaultKeymap, ...historyKeymap]),
];

/** Loads path's language into each view; the returned function stops it. */
export function highlight(path: string, views: EditorView[]): () => void {
  let live = true;
  for (const v of views) loadSyntax(path, () => v.state, (language) => live && v.dispatch({ effects: syntax.reconfigure(language) }));
  return () => {
    live = false;
  };
}
