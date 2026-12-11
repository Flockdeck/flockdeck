// The code editor's context menu.
import type { EditorView } from "@codemirror/view";
import { copyOrSay, pasteOrSay, type MenuItem } from "../app/bits.tsx";
import { isMac } from "../app/ctx.ts";
import { comboLabel, editorKey } from "../settings/model.ts";
import { wordAt, type Intelligence } from "./lsp/extension.ts";
import { asFile, posAt } from "./lsp/places.ts";
import { formatCode } from "./lsp/format.ts";
import { clips } from "./clips.ts";
import { toggleComment } from "@codemirror/commands";
import type { Command } from "@codemirror/view";
import type { EditorKey } from "../settings/model.ts";
import { joinLines, toggleCase } from "./textops.ts";

const editing: [EditorKey, string, Command][] = [
  ["comment", "Comment or uncomment", toggleComment],
  ["joinLines", "Join lines", joinLines],
  ["toggleCase", "Toggle case", toggleCase],
];

/**
 * Cut, copy, paste and select all, then what the language server can do at
 * pos and to the file when there is one, then the file's own items.
 */
export function editorItems(
  view: EditorView,
  pos: number,
  on: Pick<Intelligence, "goTo" | "usages" | "hierarchy" | "rename" | "organizeImports"> | undefined,
  say: (text: string) => void,
  file: readonly MenuItem[] = [],
): MenuItem[] {
  const { state } = view;
  const { from, to } = state.selection.main;
  const text = state.sliceDoc(from, to);
  const locked = state.readOnly;
  const key = (combo: string) => comboLabel(combo, isMac());
  const items: MenuItem[] = [
    {
      label: "Cut",
      hint: key("Mod+KeyX"),
      disabled: locked || !text,
      run: () =>
        void copyOrSay(text, say).then((ok) => {
          if (ok) {
            clips.add(text);
            view.dispatch({ changes: { from, to }, userEvent: "delete.cut" });
          }
          view.focus();
        }),
    },
    {
      label: "Copy",
      hint: key("Mod+KeyC"),
      disabled: !text,
      run: () =>
        void copyOrSay(text, say).then((ok) => {
          if (ok) clips.add(text);
          view.focus();
        }),
    },
    {
      label: "Paste",
      hint: key("Mod+KeyV"),
      disabled: locked,
      run: () =>
        pasteOrSay((t) => {
          view.dispatch(view.state.replaceSelection(asFile(view.state, t)), { userEvent: "input.paste", scrollIntoView: true });
          view.focus();
        }, say),
    },
    {
      label: "Select all",
      hint: key("Mod+KeyA"),
      separated: true,
      run: () => {
        view.dispatch({ selection: { anchor: 0, head: state.doc.length } });
        view.focus();
      },
    },
    // Also the way to them where a browser keeps the key, as Ctrl+Shift+J.
    ...editing.map(([id, label, run]) => ({ label, hint: key(editorKey(id)), disabled: locked, separated: id === "comment", run: () => (run(view), view.focus()) })),
  ];
  if (on) {
    const word = wordAt(state, pos);
    const at = posAt(state.doc, pos);
    if (word) {
      items.push(
        { label: "Go to definition", hint: key(editorKey("definition")), separated: true, run: () => on.goTo("definitions", at, word) },
        { label: "Go to type definition", hint: key(editorKey("typeDefinition")), run: () => on.goTo("typeDefinitions", at, word) },
        { label: "Go to implementations", hint: key(editorKey("implementation")), run: () => on.goTo("implementations", at, word) },
        { label: "Find usages", hint: key(editorKey("usages")), run: () => on.usages(at, word) },
        { label: "Call hierarchy", hint: key(editorKey("callHierarchy")), run: () => on.hierarchy(at, "calls") },
        { label: "Type hierarchy", hint: key(editorKey("typeHierarchy")), run: () => on.hierarchy(at, "types") },
        { label: "Rename...", hint: key(editorKey("rename")), disabled: locked, run: () => on.rename(at, word) },
      );
    }
    items.push(
      { label: "Reformat code", hint: key(editorKey("format")), separated: !word, disabled: locked, run: () => void formatCode(view) },
      { label: "Optimize imports", hint: key(editorKey("organizeImports")), disabled: locked, run: () => on.organizeImports(posAt(state.doc, state.doc.length)) },
    );
  }
  file.forEach((item, i) => items.push(i === 0 ? { ...item, separated: true } : item));
  return items;
}
