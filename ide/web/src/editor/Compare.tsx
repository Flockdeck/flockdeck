// Two texts side by side: by default the disk's version on the left and the
// unsaved text on the right.
import { useEffect, useRef } from "preact/hooks";
import { EditorState } from "@codemirror/state";
import { EditorView, lineNumbers } from "@codemirror/view";
import { MergeView } from "@codemirror/merge";
import { look } from "./CodeEditor.tsx";
import { loadSyntax, syntax, syntaxOf } from "./syntax.ts";

export function Compare(p: { path: string; left: string; right: string; wrap?: boolean; names?: [left: string, right: string] }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const side = (doc: string, name: string) => ({
      doc,
      extensions: [
        lineNumbers(),
        p.wrap ? EditorView.lineWrapping : [],
        syntaxOf(p.path),
        look,
        EditorState.readOnly.of(true),
        EditorView.contentAttributes.of({ "aria-label": name }),
      ],
    });
    const view = new MergeView({
      a: side(p.left, p.names?.[0] ?? "On disk"),
      b: side(p.right, p.names?.[1] ?? "Your unsaved text"),
      parent: host.current!,
    });
    let live = true;
    for (const side of [view.a, view.b]) {
      loadSyntax(p.path, () => side.state, (language) => live && side.dispatch({ effects: syntax.reconfigure(language) }));
    }
    return () => {
      live = false;
      view.destroy();
    };
  }, [p.path, p.left, p.right, p.names?.[0], p.names?.[1]]);
  return <div class="editor editor-compare" ref={host} />;
}
