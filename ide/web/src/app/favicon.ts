// The tab's icon shows the state of every session the window knows: the mark
// with an amber slot when one waits for the user, a cyan slot while one works,
// and a hollow grey slot when nothing runs. The three files (public/icon*.svg)
// differ only in the slot. Added to the home screen, the app's icon also
// carries the number of sessions waiting, and the page's title starts with it.
import type { Session } from "../../../proto/ts/proto.ts";
import { waitingCount } from "../sessions/order.ts";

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
    const n = waitingCount(sessions.get().sessions);
    if (n === shown) return;
    shown = n;
    // A browser that refuses, as one does for a page not installed, changes nothing.
    void (n > 0 ? badger.setAppBadge!(n) : (badger.clearAppBadge?.() ?? badger.setAppBadge!(0))).catch(() => {});
  };
  update();
  return sessions.subscribe(update);
}

/** The page's title: how many sessions wait, before the app's name, so a browser tab or window list shows it. */
export const titleFor = (sessions: readonly Pick<Session, "state">[] | undefined, machine?: string): string => {
  const n = waitingCount(sessions);
  // A tab on another computer names it: two tabs may be on two machines.
  const name = machine ? `${machine} · Flockdeck` : "Flockdeck";
  return n > 0 ? `(${n}) ${name}` : name;
};

/** Keeps the page's title at the number of sessions waiting; returns the unsubscribe. */
export function followTitle(sessions: SessionStore, doc: { title: string } | undefined = globalThis.document, machine: () => string | undefined = () => undefined): () => void {
  if (!doc) return () => {};
  const update = () => {
    const title = titleFor(sessions.get().sessions, machine());
    if (doc.title !== title) doc.title = title;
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
