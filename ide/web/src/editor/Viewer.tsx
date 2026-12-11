// One text, read only, as a file at a commit is shown.
import { useEffect, useRef } from "preact/hooks";
import { EditorView } from "@codemirror/view";
import { highlight, readOnlyText } from "./readonly.ts";

export function Viewer(p: { path: string; text: string; name: string }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const view = new EditorView({ doc: p.text, extensions: readOnlyText(p.path, p.name), parent: host.current! });
    const stop = highlight(p.path, [view]);
    return () => {
      stop();
      view.destroy();
    };
  }, [p.path, p.text, p.name]);
  return <div class="editor" ref={host} />;
}
