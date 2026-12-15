// Tells the host which sessions this window has on screen, so a session the
// person is looking at is not pushed to their phone as well, and whether the
// window has the focus, so a push waits a moment for an answer here.
import type { Controller } from "../app/controller.ts";
import { hostHas } from "../app/hostcaps.ts";

/** Reports what is on screen as it changes, and nothing while the page is out of view. Returns what stops it. */
export function reportShowing(
  app: Controller,
  page: Pick<Document, "visibilityState" | "hasFocus" | "addEventListener" | "removeEventListener">,
  win: Pick<Window, "addEventListener" | "removeEventListener"> = globalThis as unknown as Window,
): () => void {
  // What the host was last told on this connection; undefined after a new one.
  let told: string | undefined;
  const send = () => {
    if (app.state.conn.status !== "connected") return void (told = undefined);
    const shown = page.visibilityState === "visible";
    const sessions = shown ? app.visibleSessions() : [];
    // An older host has no word for it; it then pushes as it always has.
    const focused = shown && page.hasFocus() && hostHas(app, "pushFocus");
    const now = `${focused} ${sessions.join(" ")}`;
    if (now === told) return;
    told = now;
    void app.transport.call("push.showing", { sessions, ...(focused && { focused }) }).catch(() => {}); // a host from before it
  };
  send();
  const off = app.store.subscribe(send);
  page.addEventListener("visibilitychange", send);
  win.addEventListener("focus", send);
  win.addEventListener("blur", send);
  return () => {
    off();
    page.removeEventListener("visibilitychange", send);
    win.removeEventListener("focus", send);
    win.removeEventListener("blur", send);
  };
}
