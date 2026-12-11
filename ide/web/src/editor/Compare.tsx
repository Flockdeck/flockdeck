// Two texts side by side: by default the disk's version on the left and the
// unsaved text on the right.
import { useEffect, useRef } from "preact/hooks";
import { MergeView } from "@codemirror/merge";
import { highlight, readOnlyText } from "./readonly.ts";

export function Compare(p: { path: string; left: string; right: string; wrap?: boolean; names?: [left: string, right: string] }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const side = (doc: string, name: string) => ({ doc, extensions: readOnlyText(p.path, name, p.wrap) });
    const view = new MergeView({
      a: side(p.left, p.names?.[0] ?? "On disk"),
      b: side(p.right, p.names?.[1] ?? "Your unsaved text"),
      parent: host.current!,
    });
    const stop = highlight(p.path, [view.a, view.b]);
    return () => {
      stop();
      view.destroy();
    };
  }, [p.path, p.left, p.right, p.names?.[0], p.names?.[1]]);
  return <div class="editor editor-compare" ref={host} />;
}
