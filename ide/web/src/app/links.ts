// Links that leave the page: in the desktop app's window the browser opens
// them. Apart from desktopPost.ts, which the entry needs and these not.
import { desktopMessages, desktopPost } from "./desktopPost.ts";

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
