// x-compare: the disk's version on the left, the unsaved text on the right.
import { useEffect, useRef } from "preact/hooks";
import { EditorState } from "@codemirror/state";
import { EditorView, lineNumbers } from "@codemirror/view";
import { MergeView } from "@codemirror/merge";
import { language, look } from "./CodeEditor.tsx";

export function Compare(p: { path: string; left: string; right: string; wrap?: boolean }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const side = (doc: string, name: string) => ({
      doc,
      extensions: [
        lineNumbers(),
        p.wrap ? EditorView.lineWrapping : [],
        language(p.path),
        look,
        EditorState.readOnly.of(true),
        EditorView.contentAttributes.of({ "aria-label": name }),
      ],
    });
    const view = new MergeView({
      a: side(p.left, "On disk"),
      b: side(p.right, "Your unsaved text"),
      parent: host.current!,
    });
    return () => view.destroy();
  }, [p.path, p.left, p.right]);
  return <div class="editor editor-compare" ref={host} />;
}
