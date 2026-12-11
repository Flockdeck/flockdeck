// What every read-only view of a file's text has: line numbers, its syntax,
// the editor's look and a name for screen readers.
import { EditorState, type Extension } from "@codemirror/state";
import { EditorView, lineNumbers } from "@codemirror/view";
import { look } from "./CodeEditor.tsx";
import { loadSyntax, syntax, syntaxOf } from "./syntax.ts";

export const readOnlyText = (path: string, name: string, wrap = false): Extension[] => [
  lineNumbers(),
  wrap ? EditorView.lineWrapping : [],
  syntaxOf(path),
  look,
  EditorState.readOnly.of(true),
  EditorView.contentAttributes.of({ "aria-label": name }),
];

/** Loads path's language into each view; the returned function stops it. */
export function highlight(path: string, views: EditorView[]): () => void {
  let live = true;
  for (const v of views) loadSyntax(path, () => v.state, (language) => live && v.dispatch({ effects: syntax.reconfigure(language) }));
  return () => {
    live = false;
  };
}
