// The code editor's context menu.
import type { EditorView } from "@codemirror/view";
import { copyOrSay, pasteOrSay, type MenuItem } from "../app/bits.tsx";
import { isMac } from "../app/ctx.ts";
import { comboLabel } from "../settings/model.ts";
import { posAt, wordAt, type Intelligence } from "./lsp/extension.ts";

/** Text from outside, with its lines ended as the file ends them. */
const asFile = (view: EditorView, text: string) => text.replace(/\r\n?|\n/g, view.state.lineBreak);

/**
 * Cut, copy, paste and select all, then what the language server can do at
 * pos when there is one, then the file's own items.
 */
export function editorItems(
  view: EditorView,
  pos: number,
  on: Pick<Intelligence, "definition" | "usages" | "rename"> | undefined,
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
          if (ok) view.dispatch({ changes: { from, to }, userEvent: "delete.cut" });
          view.focus();
        }),
    },
    { label: "Copy", hint: key("Mod+KeyC"), disabled: !text, run: () => void copyOrSay(text, say).then(() => view.focus()) },
    {
      label: "Paste",
      hint: key("Mod+KeyV"),
      disabled: locked,
      run: () =>
        pasteOrSay((t) => {
          view.dispatch(view.state.replaceSelection(asFile(view, t)), { userEvent: "input.paste", scrollIntoView: true });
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
  ];
  const word = wordAt(state, pos);
  if (on && word) {
    const at = posAt(state.doc, pos);
    items.push(
      { label: "Go to definition", hint: key("Mod+KeyB"), separated: true, run: () => on.definition(at, word) },
      { label: "Find usages", hint: key("Alt+F7"), run: () => on.usages(at, word) },
      { label: "Rename...", hint: key("Shift+F6"), disabled: locked, run: () => on.rename(at, word) },
    );
  }
  file.forEach((item, i) => items.push(i === 0 ? { ...item, separated: true } : item));
  return items;
}
