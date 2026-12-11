// The editor's own keys, read by key code as the app's shortcuts are.
import { keymap, type Command } from "@codemirror/view";
import type { Extension } from "@codemirror/state";
import { editorKeyList, editorKeyOf, pressedCombo, type EditorKey } from "../settings/model.ts";

/** Runs the command for each of the editor's keys that has one. */
export function editorKeys(commands: Partial<Record<EditorKey, Command>>, mac: boolean): Extension {
  return keymap.of([
    {
      any(view, e) {
        // AltGr is Ctrl+Alt on Windows, and types a character there.
        if (e.type !== "keydown" || e.getModifierState?.("AltGraph")) return false;
        const combo = pressedCombo(e, mac);
        const key = editorKeyList.find((k) => editorKeyOf(k, mac) === combo || k.also?.includes(combo!));
        const run = key && commands[key.id];
        return run ? run(view) : false;
      },
    },
  ]);
}
