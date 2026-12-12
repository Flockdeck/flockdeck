// The tab's icon shows the state of every session the window knows: the mark
// with an amber slot when one waits for the user, a cyan slot while one works,
// and a hollow grey slot when nothing runs. The three files (public/icon*.svg)
// differ only in the slot. Added to the home screen, the app's icon also
// carries the number of sessions waiting.
import type { Session } from "../../../proto/ts/proto.ts";

export type Mark = "waiting" | "working" | "idle";

export function markFor(sessions: readonly Pick<Session, "state">[] | undefined): Mark {
  if (sessions?.some((s) => s.state === "waiting")) return "waiting";
  if (sessions?.some((s) => s.state === "working" || s.state === "starting")) return "working";
  return "idle";
}

export const markHref: Record<Mark, string> = { waiting: "/icon-waiting.svg", working: "/icon.svg", idle: "/icon-idle.svg" };

interface IconLink {
  getAttribute(name: string): string | null;
  setAttribute(name: string, value: string): void;
}

type SessionStore = { get(): { sessions: readonly Pick<Session, "state">[] | undefined }; subscribe(l: () => void): () => void };

/** The parts of navigator that badge an installed app's icon. */
export interface Badger {
  setAppBadge?(count: number): Promise<void>;
  clearAppBadge?(): Promise<void>;
}

/** Keeps the installed app's badge at the number of sessions waiting; returns the unsubscribe. */
export function followBadge(sessions: SessionStore, badger: Badger | undefined = globalThis.navigator as Badger | undefined): () => void {
  if (!badger?.setAppBadge) return () => {};
  let shown = -1;
  const update = () => {
    const n = sessions.get().sessions?.filter((s) => s.state === "waiting").length ?? 0;
    if (n === shown) return;
    shown = n;
    // A browser that refuses, as one does for a page not installed, changes nothing.
    void (n > 0 ? badger.setAppBadge!(n) : (badger.clearAppBadge?.() ?? badger.setAppBadge!(0))).catch(() => {});
  };
  update();
  return sessions.subscribe(update);
}

/** Keeps the icon link in step with the sessions; returns the unsubscribe. */
export function followFavicon(
  sessions: SessionStore,
  link: IconLink | null | undefined = globalThis.document?.querySelector<HTMLLinkElement>('link[rel="icon"]'),
): () => void {
  if (!link) return () => {};
  const update = () => {
    const href = markHref[markFor(sessions.get().sessions)];
    if (link.getAttribute("href") !== href) link.setAttribute("href", href);
  };
  update();
  return sessions.subscribe(update);
}
