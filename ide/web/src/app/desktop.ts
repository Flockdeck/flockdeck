// The desktop app around the page: what the page posts to it, and the
// commands it sends back. In a browser tab there is no desktop app, and none
// of this runs.
import { inDesktopWindow } from "../devices/model.ts";
import { bindingOf, shortcutList, type Bindings, type Shortcut } from "../settings/model.ts";

export type Post = (message: string) => void;

interface Bridges {
  location?: { search: string };
  chrome?: { webview?: { postMessage?: Post } };
  webkit?: { messageHandlers?: { external?: { postMessage?: Post } } };
}

/** How to reach the desktop app, or undefined outside its window. */
export function desktopPost(w: Bridges = globalThis as Bridges): Post | undefined {
  if (!inDesktopWindow(w.location?.search)) return undefined;
  const edge = w.chrome?.webview;
  if (edge?.postMessage) return (m) => edge.postMessage!(m);
  const webkit = w.webkit?.messageHandlers?.external;
  if (webkit?.postMessage) return (m) => webkit.postMessage!(m);
  return undefined;
}

/** The messages the page posts. Those with a body take it as JSON after the name. */
export const desktopMessages = {
  /** The page has its sessions, and can take commands. */
  ready: "flockdeck:ready",
  /** The Notifications settings, as the app applies them with the window closed: {notify, finished}. */
  notify: "flockdeck:notify:",
  /** Send a test notification. */
  notifyTest: "flockdeck:notifyTest",
  /** The macOS menu's actions: [{id, label, accel}]. */
  menu: "flockdeck:menu:",
} as const;

/** What the app's notifications follow, from the window's Notifications settings. */
export const notifyMessage = (s: { browser: boolean; finished: boolean; helpers: boolean }) =>
  desktopMessages.notify + JSON.stringify({ notify: s.browser, finished: s.finished, helpers: s.helpers });

/** A command from the tray, a notification or the macOS menu. */
export type DesktopCommand =
  | { kind: "session"; id: string }
  | { kind: "pair" }
  | { kind: "quit" }
  | { kind: "shortcut"; id: Shortcut };

/** The event the app dispatches on the window with a command as its detail. */
export const commandEvent = "flockdeck:command";

/** The command an event carries, if it is one this page knows. */
export function commandOf(detail: unknown): DesktopCommand | undefined {
  const c = detail as Partial<{ kind: string; id: unknown }> | null;
  switch (c?.kind) {
    case "session":
      return typeof c.id === "string" && c.id ? { kind: "session", id: c.id } : undefined;
    case "pair":
    case "quit":
      return { kind: c.kind };
    case "shortcut":
      return shortcutList.some((s) => s.id === c.id) ? { kind: "shortcut", id: c.id as Shortcut } : undefined;
  }
  return undefined;
}

/** One action in the macOS menu, with its keys as the menu writes them, and the menu it goes in. */
export interface MenuAction {
  id: Shortcut;
  label: string;
  menu: "app" | "view" | "go";
  accel?: string;
}

/** The tool windows and panels go in View; Settings in the app's own menu, as on every Mac; the rest in Go. */
const view = new Set<Shortcut>(["files", "sessions", "changes", "worktrees", "team", "structure", "problems", "dock", "splitRight"]);
const menuOf = (id: Shortcut): MenuAction["menu"] => (id === "settings" ? "app" : view.has(id) ? "view" : "go");

/**
 * The actions the macOS menu carries, with the keys the settings give them.
 * A menu's keys reach it before the page; no Mac binding is one of the
 * editor's own (refused keeps them apart), so the editor loses none.
 */
export function menuActions(changed: Bindings): MenuAction[] {
  return shortcutList.map(({ id, label }) => {
    const accel = accelerator(bindingOf(id, changed, true));
    const action: MenuAction = { id, label, menu: menuOf(id) };
    return accel ? { ...action, accel } : action;
  });
}

const keyNames: Record<string, string> = { Backslash: "\\", Minus: "-", Equal: "=", BracketLeft: "[", BracketRight: "]", Comma: "," };
const modifierNames: Record<string, string> = { Mod: "CmdOrCtrl", Ctrl: "Ctrl", Alt: "OptionOrAlt", Shift: "Shift" };

/** A combo as the settings write it (Mod+Shift+KeyF) in the desktop app's menu terms (CmdOrCtrl+Shift+f). */
export function accelerator(combo: string): string | undefined {
  const parts = combo.split("+");
  const code = parts.pop() ?? "";
  const mods = parts.map((m) => modifierNames[m]);
  if (mods.some((m) => !m)) return undefined;
  const key = /^Key[A-Z]$/.test(code) ? code.slice(3).toLowerCase() : /^Digit\d$/.test(code) ? code.slice(5) : /^F\d{1,2}$/.test(code) ? code : keyNames[code];
  return key ? [...mods, key].join("+") : undefined;
}
