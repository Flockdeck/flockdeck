// Two texts side by side: by default the disk's version on the left and the
// unsaved text on the right. With edit, the left side can be changed, and
// each change is passed to it; text given from outside replaces what it shows.
import { useEffect, useRef, useState } from "preact/hooks";
import { MergeView } from "@codemirror/merge";
import { syncText } from "./buffertext.ts";
import { editableText, highlight, readOnlyText } from "./readonly.ts";

export function Compare(p: { path: string; left: string; right: string; wrap?: boolean; names?: [left: string, right: string]; edit?: (text: string) => void }) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<MergeView>(undefined);
  const edit = useRef(p.edit);
  edit.current = p.edit;
  const editable = !!p.edit;
  // Endings that changed on disk need the side made again with the new ones.
  const [made, remake] = useState(0);
  useEffect(() => {
    const left = p.names?.[0] ?? "On disk";
    const v = new MergeView({
      a: { doc: p.left, extensions: editable ? editableText(p.path, left, p.left, (t) => edit.current?.(t), p.wrap) : readOnlyText(p.path, left, p.wrap) },
      b: { doc: p.right, extensions: readOnlyText(p.path, p.names?.[1] ?? "Your unsaved text", p.wrap) },
      parent: host.current!,
    });
    view.current = v;
    const stop = highlight(p.path, [v.a, v.b]);
    return () => {
      stop();
      v.destroy();
      view.current = undefined;
    };
    // An editable side keeps its view, caret and undo while it is typed in.
  }, [p.path, editable ? made : p.left, p.right, p.names?.[0], p.names?.[1], editable]);
  useEffect(() => {
    const a = view.current?.a;
    if (editable && a && !syncText(a, p.left)) remake((n) => n + 1);
  }, [p.left, editable]);
  return <div class="editor editor-compare" ref={host} />;
}
