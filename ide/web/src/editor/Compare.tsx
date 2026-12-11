// Two texts side by side: by default the disk's version on the left and the
// unsaved text on the right. With edit, the left side can be changed, and
// each change is passed to it; text given from outside replaces what it shows.
// Unified, for a narrow screen, shows the right text in one column with the
// left's lines struck through where they differ, read only.
import { useEffect, useRef, useState } from "preact/hooks";
import { MergeView, unifiedMergeView } from "@codemirror/merge";
import { EditorView } from "@codemirror/view";
import { syncText } from "./buffertext.ts";
import { editableText, highlight, readOnlyText } from "./readonly.ts";

export function Compare(p: {
  path: string;
  left: string;
  right: string;
  wrap?: boolean;
  names?: [left: string, right: string];
  edit?: (text: string) => void;
  unified?: boolean;
}) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<MergeView>(undefined);
  const edit = useRef(p.edit);
  edit.current = p.edit;
  const editable = !!p.edit;
  // Endings that changed on disk need the side made again with the new ones.
  const [made, remake] = useState(0);
  useEffect(() => {
    if (p.unified) {
      const v = new EditorView({
        doc: p.right,
        extensions: [...readOnlyText(p.path, p.names?.[1] ?? "Your unsaved text", true), unifiedMergeView({ original: p.left, mergeControls: false })],
        parent: host.current!,
      });
      const stop = highlight(p.path, [v]);
      return () => (stop(), v.destroy());
    }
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
  }, [p.path, editable ? made : p.left, p.right, p.names?.[0], p.names?.[1], editable, p.unified]);
  useEffect(() => {
    const a = view.current?.a;
    if (editable && a && !syncText(a, p.left)) remake((n) => n + 1);
  }, [p.left, editable]);
  return <div class={p.unified ? "editor editor-compare editor-unified" : "editor editor-compare"} ref={host} />;
}
