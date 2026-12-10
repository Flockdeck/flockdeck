import type { Storage } from "../app/storage.ts";
// Notices that a session is waiting. The settings are this
// client's own. A browser notification carries fixed text only: it can show on
// a locked screen, so it names no project, command or session.
export interface NotifySettings {
  /** The notice inside the window. */
  inApp: boolean;
  /** The browser's own notification. */
  browser: boolean;
  /** Also when a session finishes its turn, not only when it waits. */
  finished: boolean;
}

const key = "flockdeck.notify";

export function readSettings(storage: Storage): NotifySettings {
  try {
    const v = JSON.parse(storage.getItem(key) ?? "{}") as Partial<NotifySettings>;
    return { inApp: v.inApp !== false, browser: v.browser === true, finished: v.finished === true };
  } catch {
    return { inApp: true, browser: false, finished: false };
  }
}

export const writeSettings = (storage: Storage, s: NotifySettings): void => storage.setItem(key, JSON.stringify(s));

export type Permission = "granted" | "denied" | "default" | "unsupported";

export interface Notifier {
  permission(): Permission;
  ask(): Promise<Permission>;
  /** Shows the fixed text. Reports false where the browser will not. */
  show(onClick?: () => void): boolean;
}

export const title = "Flockdeck";
export const body = "Something needs you";
/** The mark with its waiting slot, as the service worker shows it. */
export const icon = "/icon-waiting-192.png";

export function browserNotifier(api: typeof Notification | undefined = globalThis.Notification): Notifier {
  return {
    permission: () => api?.permission ?? "unsupported",
    ask: async () => (api ? api.requestPermission() : "unsupported"),
    show(onClick) {
      if (api?.permission !== "granted") return false;
      try {
        // One at a time: a later one replaces it.
        const n = new api(title, { body, icon, tag: "flockdeck-waiting" });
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
