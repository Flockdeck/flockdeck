// Tells the host which sessions this window has on screen, so a session the
// person is looking at is not pushed to their phone as well.
import type { Controller } from "../app/controller.ts";

/** Reports what is on screen as it changes, and nothing while the page is out of view. Returns what stops it. */
export function reportShowing(app: Controller, page: Pick<Document, "visibilityState" | "addEventListener" | "removeEventListener">): () => void {
  // What the host was last told on this connection; undefined after a new one.
  let told: string | undefined;
  const send = () => {
    if (app.state.conn.status !== "connected") return void (told = undefined);
    const sessions = page.visibilityState === "visible" ? app.visibleSessions() : [];
    const now = sessions.join(" ");
    if (now === told) return;
    told = now;
    void app.transport.call("push.showing", { sessions }).catch(() => {}); // a host from before it
  };
  send();
  const off = app.store.subscribe(send);
  page.addEventListener("visibilitychange", send);
  return () => {
    off();
    page.removeEventListener("visibilitychange", send);
  };
}
