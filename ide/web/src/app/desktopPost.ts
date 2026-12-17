// How the page reaches the desktop app around it, apart from desktop.ts so
// that what posts a notification does not load the shortcut tables.
import { inDesktopWindow } from "./inwindow.ts";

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
  /** A web address for the browser, as a JSON string. */
  open: "flockdeck:open:",
  /** Whether the page has unsaved edits, true or false: the app does not restart into an update while it has. */
  unsaved: "flockdeck:unsaved:",
} as const;
