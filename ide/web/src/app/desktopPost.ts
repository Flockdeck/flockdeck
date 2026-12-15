// How the page reaches the desktop app around it, apart from desktop.ts so
// that what posts a notification does not load the shortcut tables.
import { inDesktopWindow } from "../devices/model.ts";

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
} as const;

type Open = (url: string, target: string, features: string) => unknown;

/**
 * Opens a web address in the browser. The desktop app's window opens no
 * windows of its own, so there the app is asked to.
 */
export function openLink(url: string, post = desktopPost(), open: Open = (u, t, f) => globalThis.open?.(u, t, f)): void {
  if (post) post(desktopMessages.open + JSON.stringify(url));
  else open(url, "_blank", "noopener,noreferrer");
}

/**
 * The web address a click on a link would leave the page for, if it is one:
 * a link to another site, which in the desktop app's window belongs in the
 * browser. A link within the page is left to the page.
 */
export function leavingFor(e: Pick<MouseEvent, "target" | "button">, origin: string): string | undefined {
  if (e.button > 1) return undefined;
  const a = (e.target as Element | null)?.closest?.("a[href]") as HTMLAnchorElement | null | undefined;
  if (!a) return undefined;
  let u: URL;
  try {
    u = new URL(a.getAttribute("href")!, origin);
  } catch {
    return undefined;
  }
  return (u.protocol === "https:" || u.protocol === "http:") && u.origin !== origin ? u.href : undefined;
}
