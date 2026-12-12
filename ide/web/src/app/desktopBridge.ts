// The page's side of the desktop app: it tells the app what its tray,
// notifications and menu need, and does the commands they send.
import { useEffect } from "preact/hooks";
import type { Controller } from "./controller.ts";
import { isMac, useApp } from "./ctx.ts";
import { commandEvent, commandOf, desktopMessages, desktopPost, menuActions, notifyMessage, type Post } from "./desktop.ts";
import { perform } from "./perform.ts";
import { focusOf, shortcutAction } from "./shortcuts.ts";
import { changedOn } from "../settings/model.ts";

/** Connects the page to the desktop app around it, in its window only. */
export function useDesktopApp(): void {
  const app = useApp();
  useEffect(() => {
    const post = desktopPost();
    return post ? connectDesktop(app, post, window, isMac()) : undefined;
  }, []);
}

/**
 * Posts the Notifications settings as they change, the macOS menu's actions
 * as the shortcuts change, and that the page is ready once it has its
 * sessions; and does the commands dispatched on target. Returns what stops it.
 */
export function connectDesktop(app: Controller, post: Post, target: EventTarget, mac: boolean): () => void {
  let ready = false;
  let notify: unknown;
  let settings: unknown;
  const sync = () => {
    const s = app.state;
    if (s.notify !== notify) {
      notify = s.notify;
      post(notifyMessage(s.notify));
    }
    if (mac && s.settings !== settings) {
      settings = s.settings;
      post(desktopMessages.menu + JSON.stringify(menuActions(changedOn(s.settings, true))));
    }
    if (!ready && s.sessions) {
      ready = true;
      post(desktopMessages.ready);
    }
  };
  sync();
  const off = app.store.subscribe(sync);
  const onCommand = (e: Event) => {
    const c = commandOf((e as CustomEvent).detail);
    if (c?.kind === "session") app.openSession(c.id);
    else if (c?.kind === "pair") app.openSettings("devices");
    else if (c?.kind === "quit") app.askQuit();
    else if (c?.kind === "shortcut") {
      // As from its keys: a modal dialog owns the keyboard.
      if (app.state.dialog || app.state.conn.status !== "connected") return;
      const action = shortcutAction(c.id, focusOf(globalThis.document?.activeElement));
      if (action && action.type !== "escape") perform(app, action);
    }
  };
  target.addEventListener(commandEvent, onCommand);
  return () => {
    off();
    target.removeEventListener(commandEvent, onCommand);
  };
}
