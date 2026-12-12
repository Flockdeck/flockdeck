// One text, read only, as a file at a commit is shown.
import { useEffect, useRef } from "preact/hooks";
import { EditorView } from "@codemirror/view";
import { offsetIn } from "./lsp/places.ts";
import { highlight, readOnlyText } from "./readonly.ts";

/** With line, from 1, the caret starts there, at col, and the line is in view. */
export function Viewer(p: { path: string; text: string; name: string; line?: number | undefined; col?: number | undefined }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const view = new EditorView({ doc: p.text, extensions: readOnlyText(p.path, p.name), parent: host.current! });
    if (p.line) {
      const at = offsetIn(view.state.doc, { line: p.line - 1, character: (p.col ?? 1) - 1 });
      view.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: "center" }) });
    }
    const stop = highlight(p.path, [view]);
    return () => {
      stop();
      view.destroy();
    };
  }, [p.path, p.text, p.name, p.line, p.col]);
  return <div class="editor" ref={host} />;
}
