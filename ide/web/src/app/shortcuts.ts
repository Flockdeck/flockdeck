// The shortcuts, as changed in the settings. A focused terminal
// gets every key except the Alt shortcuts for tools, dock and waiting sessions,
// and a focused editor keeps its own keys.
import { bindingOf, comboOf, editorKeyList, editorKeyOf, shortcutList, type Bindings, type Shortcut } from "../settings/model.ts";

export type Action =
  | { type: "commandBox"; chip: "Everything" | "Symbols" | "Text in files" | "Recent files" | "Recent locations" | "Bookmarks" }
  | { type: "go"; step: 1 | -1 }
  | { type: "toggleBookmark" }
  | { type: "mnemonicBookmark" }
  | { type: "tool"; tool: "files" | "sessions" | "changes" | "worktrees" | "team" | "structure" }
  | { type: "dock" }
  | { type: "problems" }
  | { type: "waiting"; step: 1 | -1 }
  | { type: "session"; step: 1 | -1 }
  | { type: "save" }
  | { type: "replace" }
  | { type: "rerun" }
  | { type: "runToCursor" }
  | { type: "evaluate" }
  | { type: "settings" }
  | { type: "help" }
  | { type: "goToLine" }
  | { type: "selectInFiles" }
  | { type: "splitRight" }
  | { type: "region"; step: 1 | -1 }
  | { type: "escape" };

/**
 * Go to line's key, in the installed app's window only: Ctrl+G, or Cmd+L on
 * a Mac, as in JetBrains IDEs. In a browser tab the browser has them (find
 * next, the address bar), and ":" in Search does the same.
 */
export const goToLineKey = (mac: boolean) => (mac ? "Mod+KeyL" : "Mod+KeyG");

export interface Key {
  code: string;
  key: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  repeat?: boolean;
}

export type Focus = "terminal" | "editor" | "other";

/** Where an element is, as the shortcuts care: in a terminal, an editor, or elsewhere. */
export function focusOf(el: Element | null | undefined): Focus {
  return el?.closest?.(".term") ? "terminal" : el?.closest?.("[data-editor]") ? "editor" : "other";
}

/** What a key press means, or undefined to leave it where it is. */
export function actionFor(e: Key, focus: Focus, mac: boolean, changed: Bindings = {}, desktopWindow = false): Action | undefined {
  const combo = comboOf(e, mac);
  if (focus === "editor" && editorKeyList.some((k) => editorKeyOf(k, mac) === combo)) return undefined;
  if (desktopWindow && focus !== "terminal" && combo === goToLineKey(mac)) return { type: "goToLine" };
  const hit = combo && shortcutList.find((x) => bindingOf(x.id, changed, mac) === combo);
  if (hit) return shortcutAction(hit.id, focus);
  if (e.altKey || e.ctrlKey || e.metaKey) return undefined;
  // F6 and Shift+F6 move between the window's regions, from a terminal too.
  // The editor keeps Shift+F6, which is Rename there.
  if (e.key === "F6" && !(e.shiftKey && focus === "editor")) return { type: "region", step: e.shiftKey ? -1 : 1 };
  if (focus === "terminal") return undefined;
  if (e.key === "F1") return { type: "help" };
  if (e.key === "Escape") return { type: "escape" };
  return undefined;
}

/** What a shortcut does with focus where it is, from its keys or the desktop app's menu. Undefined where it does nothing, as in a terminal for one that leaves the terminal its keys. */
export function shortcutAction(id: Shortcut, focus: Focus): Action | undefined {
  if (focus === "terminal" && !shortcutList.find((x) => x.id === id)?.terminal) return undefined;
  switch (id) {
    case "commandBox":
      return { type: "commandBox", chip: "Everything" };
    case "findInFiles":
      return { type: "commandBox", chip: "Text in files" };
    case "goToSymbol":
      return { type: "commandBox", chip: "Symbols" };
    case "recentFiles":
      return { type: "commandBox", chip: "Recent files" };
    case "recentLocations":
      return { type: "commandBox", chip: "Recent locations" };
    case "bookmarks":
      return { type: "commandBox", chip: "Bookmarks" };
    case "settings":
      return { type: "settings" };
    case "splitRight":
      return { type: "splitRight" };
    case "selectInFiles":
      return { type: "selectInFiles" };
    case "back":
      return { type: "go", step: -1 };
    case "forward":
      return { type: "go", step: 1 };
    case "toggleBookmark":
      return { type: "toggleBookmark" };
    case "mnemonicBookmark":
      return { type: "mnemonicBookmark" };
    case "save":
      return focus === "editor" ? { type: "save" } : undefined;
    case "dock":
      return { type: "dock" };
    case "replace":
      return { type: "replace" };
    case "problems":
      return { type: "problems" };
    case "rerun":
      return { type: "rerun" };
    case "runToCursor":
      return { type: "runToCursor" };
    case "evaluate":
      return { type: "evaluate" };
    case "waitingNext":
      return { type: "waiting", step: 1 };
    case "waitingPrev":
      return { type: "waiting", step: -1 };
    case "sessionNext":
      return { type: "session", step: 1 };
    case "sessionPrev":
      return { type: "session", step: -1 };
    default:
      return { type: "tool", tool: id };
  }
}

/**
 * Reports the second of two Shift presses with nothing in between: no other
 * key, and no click, so Shift+click to select and click again is not one.
 */
export function doubleShift(window = 400): { press(e: Key, time: number): boolean; click(): void } {
  let last = -Infinity;
  return {
    press(e, time) {
      if (e.key !== "Shift" || e.repeat || e.ctrlKey || e.altKey || e.metaKey) {
        last = -Infinity;
        return false;
      }
      const twice = time - last <= window;
      last = twice ? -Infinity : time;
      return twice;
    },
    click() {
      last = -Infinity;
    },
  };
}
