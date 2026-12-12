// The remote build's start: its code, loaded before anything can show. It
// runs before the app has loaded, so it builds its fallback from plain DOM,
// with the classes of the styles the page has already loaded.
import { pageUpdated } from "../app/updated.ts";

/**
 * Runs load, which loads the remote client and shows it. If that fails,
 * root says why and offers Reload when Flockdeck was updated since the page
 * opened, or Try again otherwise. Both reload the page: a browser may keep a
 * failed import, so importing again in the same page can fail again.
 */
export async function bootRemote(
  root: HTMLElement,
  load: () => Promise<void>,
  updated: () => Promise<boolean> = pageUpdated,
  reload: () => void = () => location.reload(),
): Promise<void> {
  try {
    await load();
  } catch {
    const old = await updated().catch(() => false);
    const text = document.createElement("p");
    text.className = "field-error";
    text.setAttribute("role", "alert");
    const action = document.createElement("button");
    action.type = "button";
    action.className = "btn";
    if (old) {
      text.textContent = "Flockdeck was updated since this page opened. Reload the page to continue.";
      action.textContent = "Reload";
    } else {
      text.textContent = "This page did not load. Check that this device is online, then try again.";
      action.textContent = "Try again";
    }
    action.onclick = reload;
    root.replaceChildren(text, action);
  }
}
