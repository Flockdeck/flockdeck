// A remote window's part in push: keeping the host's address for this browser
// current, and clearing this machine's notifications once nothing there waits.
import { useEffect } from "preact/hooks";
import type { Controller } from "../app/controller.ts";
import { clearNotices, pushBrowser, syncPush, type PushBrowser, type PushOn } from "./push.ts";

/** The window's half of turning push on: the browser's permission, and the host. */
export const pushOn = (app: Controller): PushOn => ({
  ask: () => app.notifier.ask(),
  subscribe: (endpoint, kinds) => app.transport.call("push.subscribe", { endpoint, kinds }),
});

const renewed = "flockdeck-push-renewed";

/** Whether anything on the machine waits for the person, once that is known. */
export function waitingNow(app: Controller): boolean | undefined {
  const { conn, sessions } = app.state;
  if (conn.status !== "connected" || !sessions) return undefined;
  return sessions.some((s) => s.state === "waiting");
}

/**
 * Watches the window: each connection checks the subscription, as does a
 * renewal by the worker, and the tray is cleared when the page is in view and
 * nothing waits. Returns what stops it.
 */
export function watchPush(app: Controller, machine: string, browser: PushBrowser, page: Pick<Document, "visibilityState" | "addEventListener" | "removeEventListener">): () => void {
  const sync = () =>
    void syncPush(
      browser,
      { status: () => app.transport.call("push.status", {}), subscribe: (endpoint, kinds) => app.transport.call("push.subscribe", { endpoint, kinds }) },
      machine,
      app.storage,
      app.notifier.permission(),
    ).then((said) => said && app.say(said), () => {}); // a host without push says so with an error
  let connected = false;
  let cleared = false;
  const check = () => {
    const now = app.state.conn.status === "connected";
    if (now && !connected) sync();
    connected = now;
    const waiting = waitingNow(app);
    // Once for each time nothing waits, and again after something did.
    if (waiting) cleared = false;
    else if (waiting === false && !cleared && page.visibilityState === "visible") {
      cleared = true;
      void clearNotices(browser, machine).catch(() => {});
    }
  };
  const shown = () => {
    cleared = false;
    check();
  };
  const message = (e: Event) => (e as MessageEvent).data === renewed && sync();
  const sw = browser.serviceWorker as unknown as EventTarget;
  check();
  const off = app.store.subscribe(check);
  page.addEventListener("visibilitychange", shown);
  sw.addEventListener?.("message", message);
  return () => {
    off();
    page.removeEventListener("visibilitychange", shown);
    sw.removeEventListener?.("message", message);
  };
}

/** watchPush for this page's browser, while the window is open. */
export function usePush(app: Controller, machine: string): void {
  useEffect(() => {
    const browser = pushBrowser();
    return browser ? watchPush(app, machine, browser, document) : undefined;
  }, [app, machine]);
}
