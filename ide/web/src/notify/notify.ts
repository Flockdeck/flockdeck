import { parseJSON, type Storage } from "../app/storage.ts";
import { desktopMessages, desktopPost, type Post } from "../app/desktopPost.ts";
// Notices that a session is waiting. The settings are this
// client's own. A browser notification carries fixed text only: it can show on
// a locked screen, so it names no project, command or session.
export interface NotifySettings {
  /** The notice inside the window. */
  inApp: boolean;
  /** The browser's own notification, or in the desktop app the system's. */
  browser: boolean;
  /** Also when a session finishes its turn, not only when it waits. */
  finished: boolean;
  /** When a helper finishes, whatever finished says: its branch is there to review. */
  helpers: boolean;
  /** A system notification names the session and what it needs, in place of the fixed text. Off: it can show on a locked screen. */
  names: boolean;
}

const key = "flockdeck.notify";

/** What each of the window's own switches is until it is changed. */
export const notifyByDefault = { inApp: true, finished: false, helpers: true, names: false } as const;

/** The settings kept. The desktop app's notifications are on until turned off; a browser's wait to be asked for. */
export function readSettings(storage: Storage, desktop = desktopPost() !== undefined): NotifySettings {
  const v = (parseJSON(storage.getItem(key)) ?? {}) as Partial<NotifySettings>;
  return { inApp: v.inApp ?? notifyByDefault.inApp, browser: v.browser ?? desktop, finished: v.finished ?? notifyByDefault.finished, helpers: v.helpers ?? notifyByDefault.helpers, names: v.names ?? notifyByDefault.names };
}

export const writeSettings = (storage: Storage, s: NotifySettings): void => storage.setItem(key, JSON.stringify(s));

export type Permission = "granted" | "denied" | "default" | "unsupported";

export interface Notifier {
  permission(): Permission;
  ask(): Promise<Permission>;
  /** Shows text, else the fixed text. Reports false where the browser will not. */
  show(onClick?: () => void, text?: string): boolean;
  /** Takes back the notification shown, once what it was about is dealt with. */
  clear?(): void;
  /**
   * The desktop app shows the notifications itself, from the host's sessions,
   * with the window closed too: the page shows none of its own, and show
   * sends a test.
   */
  byApp?: boolean;
}

export const title = "Flockdeck";
export const body = "Something needs you";
/** The mark with its waiting slot, as the service worker shows it. */
export const icon = "/icon-waiting-192.png";

/** The desktop app's notifier in its window, the browser's anywhere else. */
export function pageNotifier(post = desktopPost()): Notifier {
  return post ? appNotifier(post) : browserNotifier();
}

export function appNotifier(post: Post): Notifier {
  return {
    permission: () => "granted",
    ask: async () => "granted",
    show: () => (post(desktopMessages.notifyTest), true),
    byApp: true,
  };
}

export function browserNotifier(api: typeof Notification | undefined = globalThis.Notification): Notifier {
  let shown: Notification | undefined;
  return {
    clear() {
      shown?.close();
      shown = undefined;
    },
    permission: () => api?.permission ?? "unsupported",
    ask: async () => (api ? api.requestPermission() : "unsupported"),
    show(onClick, text = body) {
      if (api?.permission !== "granted") return false;
      try {
        // One at a time: a later one replaces it.
        const n = (shown = new api(title, { body: text, icon, tag: "flockdeck-waiting" }));
        n.onclick = () => {
          globalThis.focus?.();
          onClick?.();
          n.close();
        };
        return true;
      } catch {
        // Some phone browsers only notify through a service worker: push to
        // devices (push.ts) is how those are told.
        return false;
      }
    },
  };
}
